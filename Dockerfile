FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/lb ./cmd/lb \
 && CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/backend ./examples/backend

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/lb /out/backend /
COPY config.docker.json /config.json
EXPOSE 8080
ENTRYPOINT ["/lb", "-config", "/config.json"]
