FROM golang:alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1118

COPY . .
RUN templ generate && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/pubquiz ./cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
	&& adduser -D -H -u 10001 pubquiz \
	&& mkdir -p /data/uploads \
	&& chown -R pubquiz:pubquiz /data

WORKDIR /app
COPY --from=builder /out/pubquiz /app/pubquiz

USER pubquiz

ENV PORT=3000 \
	DB_PATH=/data/quiz.db \
	UPLOAD_DIR=/data/uploads

EXPOSE 3000

ENTRYPOINT ["/app/pubquiz"]
