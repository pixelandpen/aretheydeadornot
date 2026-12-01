package com.aretheydeadornot.api.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.zaxxer.hikari.HikariConfig;
import com.zaxxer.hikari.HikariDataSource;
import io.lettuce.core.RedisClient;
import io.lettuce.core.RedisURI;
import io.lettuce.core.api.StatefulRedisConnection;
import io.lettuce.core.codec.ByteArrayCodec;
import io.lettuce.core.codec.RedisCodec;
import io.lettuce.core.codec.StringCodec;
import jakarta.annotation.PreDestroy;
import java.util.Objects;
import javax.sql.DataSource;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Qualifier;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.web.servlet.config.annotation.CorsRegistry;
import org.springframework.web.servlet.config.annotation.WebMvcConfigurer;

@Configuration
public class InfrastructureConfig implements WebMvcConfigurer {
    private static final Logger log = LoggerFactory.getLogger(InfrastructureConfig.class);

    private RedisClient redisClient;
    private StatefulRedisConnection<String, byte[]> redisConnection;

    @Bean
    public AppConfig appConfig() {
        return AppConfig.fromEnv();
    }

    @Bean(name = "readReplicaDataSource", destroyMethod = "close")
    public HikariDataSource readReplicaDataSource(AppConfig cfg) {
        return createHikariPool("pg-read-replica", cfg.postgresReadReplica());
    }

    @Bean(name = "primaryWriteDataSource")
    public DataSource primaryWriteDataSource(
            AppConfig cfg,
            @Qualifier("readReplicaDataSource") HikariDataSource readReplica
    ) {
        if (Objects.equals(cfg.postgresPrimary(), cfg.postgresReadReplica())) {
            return readReplica;
        }
        return createHikariPool("pg-primary-write", cfg.postgresPrimary());
    }

    @Bean
    public com.aretheydeadornot.api.cache.HybridCache hybridCache(AppConfig cfg, ObjectMapper objectMapper) {
        StatefulRedisConnection<String, byte[]> conn = null;
        if (cfg.redis() != null && !cfg.redis().isBlank()) {
            try {
                RedisURI uri = ConnectionStringParser.parseRedis(cfg.redis());
                if (uri != null) {
                    this.redisClient = RedisClient.create(uri);
                    this.redisConnection = redisClient.connect(RedisCodec.of(StringCodec.UTF8, ByteArrayCodec.INSTANCE));
                    conn = this.redisConnection;
                }
            } catch (Exception ex) {
                log.warn("Failed to connect to Redis on startup; continuing with L1 cache only: {}", ex.getMessage());
            }
        }
        return new com.aretheydeadornot.api.cache.HybridCache(conn, objectMapper);
    }

    @Override
    public void addCorsMappings(CorsRegistry registry) {
        registry.addMapping("/**")
                .allowedOrigins("*")
                .allowedHeaders("*")
                .allowedMethods("*");
    }

    private static HikariDataSource createHikariPool(String poolName, String rawConnString) {
        ConnectionStringParser.PostgresParams params = ConnectionStringParser.parsePostgres(rawConnString);
        HikariConfig hc = new HikariConfig();
        hc.setPoolName(poolName);
        hc.setJdbcUrl(params.jdbcUrl());
        if (params.username() != null) {
            hc.setUsername(params.username());
        }
        if (params.password() != null) {
            hc.setPassword(params.password());
        }
        hc.setMaximumPoolSize(Math.max(params.maxPoolSize(), 2));
        hc.setConnectionTimeout(5000);
        // Allow startup even if DB is still booting; readiness probe checks SELECT 1.
        hc.setInitializationFailTimeout(-1);
        return new HikariDataSource(hc);
    }

    @PreDestroy
    public void cleanup() {
        if (redisConnection != null) {
            try {
                redisConnection.close();
            } catch (Exception ignored) {}
        }
        if (redisClient != null) {
            try {
                redisClient.shutdown();
            } catch (Exception ignored) {}
        }
    }
}
