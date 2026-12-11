FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /wake-bot .

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /wake-bot /wake-bot
ENV WAKE_DB_PATH=/data/wake-bot.db
USER 65532:65532
ENTRYPOINT ["/wake-bot"]
