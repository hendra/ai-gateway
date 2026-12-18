FROM golang:1.26-alpine AS build
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/ai-gateway ./cmd/ai-gateway

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/ai-gateway /usr/local/bin/ai-gateway
COPY configs/config.example.yaml /app/config.yaml

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/ai-gateway"]
CMD ["start", "--config", "/app/config.yaml"]
