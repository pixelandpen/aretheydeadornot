FROM maven:3.9-eclipse-temurin-21-alpine AS build
WORKDIR /src

COPY src/Api/pom.xml ./pom.xml
RUN mvn -B -q dependency:go-offline

COPY src/Api/src ./src
RUN mvn -B -q package -DskipTests

FROM eclipse-temurin:21-jre-alpine AS runtime
RUN adduser -D -u 10001 app
WORKDIR /app

COPY --from=build /src/target/aretheydeadornot-api-*.jar /app/app.jar
EXPOSE 8080
USER app
ENTRYPOINT ["java", "-XX:MaxRAMPercentage=75.0", "-jar", "/app/app.jar"]
