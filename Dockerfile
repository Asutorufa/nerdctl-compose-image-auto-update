FROM docker.io/library/golang:alpine AS builder

WORKDIR /image-auto-update

COPY . .

ENV GOTOOLCHAIN=auto
ENV CGO_ENABLED=0

RUN set -x\
    && apk add --no-cache make git\
    && go build -ldflags='-s -w -buildid=' -v -o image-auto-update .

FROM docker.io/library/alpine:latest

WORKDIR /image-auto-update

COPY --from=builder /image-auto-update/image-auto-update /image-auto-update/image-auto-update

RUN set -x\
    && apk update \
    && apk add --no-cache cni-plugins

ENTRYPOINT ["/image-auto-update/image-auto-update"]
