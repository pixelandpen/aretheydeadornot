package com.aretheydeadornot.api;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.aretheydeadornot.api.config.ConnectionStringParser;
import io.lettuce.core.RedisURI;
import org.junit.jupiter.api.Test;

class ConnectionStringParserTest {
    @Test
    void parsesNpgsqlConnectionString() {
        String raw = "Host=postgres-replica;Port=5432;Database=celebrities;Username=pgadmin;Password=p@ss$$word;Maximum Pool Size=50;Ssl Mode=Require";
        ConnectionStringParser.PostgresParams params = ConnectionStringParser.parsePostgres(raw);

        assertEquals("jdbc:postgresql://postgres-replica:5432/celebrities?sslmode=require", params.jdbcUrl());
        assertEquals("pgadmin", params.username());
        assertEquals("p@ss$$word", params.password());
        assertEquals(50, params.maxPoolSize());
    }

    @Test
    void parsesStackExchangeRedisConnectionString() {
        String raw = "myredis.redis.azure.net:10000,password=secret123,ssl=True,abortConnect=False";
        RedisURI uri = ConnectionStringParser.parseRedis(raw);

        assertNotNull(uri);
        assertEquals("myredis.redis.azure.net", uri.getHost());
        assertEquals(10000, uri.getPort());
        assertEquals("secret123", new String(uri.getPassword()));
        assertTrue(uri.isSsl());
    }
}
