FROM golang:1.27.5-alpine3.24 AS build
WORKDIR /src
COPY main.go .
RUN go mod init fakepay >/dev/null 2>&1 && CGO_ENABLED=0 go build -o /plugin .

FROM alpine:3.24.4
COPY --from=build /plugin /plugin
ENV PLUGIN_PORT=9000
EXPOSE 9000
ENTRYPOINT ["/plugin"]
