# syntax=docker/dockerfile:1.7
FROM node:22-alpine AS web
WORKDIR /site
COPY web/package*.json ./
RUN npm install --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26.0-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /site/dist/ ./internal/webapp/assets/
ARG TARGETOS TARGETARCH
RUN go mod tidy && CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -trimpath -o /out/chatgptclone .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && addgroup -S app && adduser -S app -G app
WORKDIR /app
COPY --from=build /out/chatgptclone /usr/local/bin/chatgptclone
ENV APP_ADDR=:8080 SERVER_HOST=0.0.0.0 SERVER_PORT=8080
USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/chatgptclone"]
