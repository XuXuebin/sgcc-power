FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/sgcc-power ./cmd/sgcc-power

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
  && addgroup -S app && adduser -S -G app app \
  && mkdir -p /data && chown app:app /data

COPY --from=builder /out/sgcc-power /usr/local/bin/sgcc-power

ENV TZ=Asia/Shanghai \
    SGCC_ADDR=:8099 \
    SGCC_DATA_DIR=/data

EXPOSE 8099
VOLUME ["/data"]
USER app

HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -T 4 -O /dev/null http://127.0.0.1:8099/ || exit 1

ENTRYPOINT ["/usr/local/bin/sgcc-power"]
