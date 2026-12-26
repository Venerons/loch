# All the languages to compare in the same system: see README.md.
FROM golang:1.27.3-trixie AS loch
COPY . /loch
WORKDIR /loch
RUN git config --global --add safe.directory /loch && go build -o /usr/local/bin/loch ./cmd/loch

FROM debian:trixie-slim AS lua
RUN apt-get update && apt-get install -y --no-install-recommends gcc make libc6-dev curl ca-certificates
RUN curl -fsSO https://www.lua.org/ftp/lua-5.5.1.tar.gz \
  && echo "1c4b4068d67061f2a2231ad2b5422e77acea1487ea9890f6320af614f4373dce  lua-5.5.1.tar.gz" | sha256sum -c \
  && tar xzf lua-5.5.1.tar.gz && make -C lua-5.5.1 linux && cp lua-5.5.1/src/lua /usr/local/bin/lua

FROM node:26.15.1-trixie-slim AS node
FROM oven/bun:1.5.0-debian AS bun

FROM python:3.15.3-slim-trixie
# GNU time measures the memory used by a program.
RUN apt-get update && apt-get install -y --no-install-recommends time libatomic1 && rm -rf /var/lib/apt/lists/*
COPY --from=loch /usr/local/bin/loch /usr/local/bin/
COPY --from=lua /usr/local/bin/lua /usr/local/bin/
COPY --from=node /usr/local/bin/node /usr/local/bin/
COPY --from=bun /usr/local/bin/bun /usr/local/bin/
COPY benchmarks/compare /compare
WORKDIR /compare
ENTRYPOINT ["python3", "run.py"]
