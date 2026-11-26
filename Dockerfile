# Build: docker build -t agent-game .
# Run:   docker run -p 8080:8080 -v agentgame-data:/data -e ADMIN_PASSWORD=... -e PUBLIC_URL=https://hra.example.com agent-game

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN mkdir -p ../server/static && npm run build

FROM golang:1.27-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/server/static ./static
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /agentgame .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H app && mkdir /data && chown app /data
USER app
COPY --from=server /agentgame /agentgame
ENV ADDR=:8080 DB_PATH=/data/agentgame.db
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/agentgame"]
