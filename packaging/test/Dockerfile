# The throwaway computer that install.sh is tested on: Debian 12 with what the tests use, and an ordinary user with sudo.
# run-tests.sh builds it once, and again when this file changes.
FROM debian:12-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl openssl procps python3 sudo wget \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home --shell /bin/bash sam \
 && echo 'sam ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/sam
