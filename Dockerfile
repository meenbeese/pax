# syntax=docker/dockerfile:1

FROM golang:1.24-bookworm AS build

ARG VERSION=dev
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/pax ./cmd/pax

FROM debian:bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
    && apt-get install --no-install-recommends --no-install-suggests -y \
        ca-certificates \
        cpio \
        cpanminus \
        gzip \
        libarchive-tools \
        npm \
        passwd \
        php-cli \
        php-pear \
        python3 \
        python3-pip \
        python3-venv \
        python3-virtualenv \
        ruby \
        ruby-rubygems \
        rpm \
        squashfs-tools \
        tar \
        xz-utils \
        zstd \
    && rm -rf /var/lib/apt/lists/*

RUN python3 -m venv /opt/pax-python \
    && /opt/pax-python/bin/pip install --no-cache-dir virtualenv virtualenv-tools3
ENV PATH="/opt/pax-python/bin:${PATH}"

COPY --from=build /out/pax /usr/local/bin/pax
WORKDIR /work
RUN useradd --uid 10001 --create-home --home-dir /home/pax pax \
    && chown pax:pax /work
USER pax
ENV HOME=/home/pax
ENTRYPOINT ["/usr/local/bin/pax"]
