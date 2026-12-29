FROM eclipse-temurin:21-jdk AS jdk
FROM git-review-marketing
RUN apt-get update && apt-get install -y --no-install-recommends openbox libxtst6 libxi6 libfreetype6 fontconfig && rm -rf /var/lib/apt/lists/*
COPY --from=jdk /opt/java/openjdk /opt/openjdk
ENV JAVA_HOME=/opt/openjdk
ENTRYPOINT ["sh", "/src/scripts/marketing/jetbrains/entrypoint.sh"]
