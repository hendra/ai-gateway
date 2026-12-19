FROM golang:1.26-alpine AS build
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/ai-gateway ./cmd/ai-gateway
RUN mkdir -p /app/data && chmod 0777 /app/data

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build --chown=nonroot:nonroot /out/ai-gateway /usr/local/bin/ai-gateway
COPY --from=build --chown=nonroot:nonroot /app/configs/config.container.yaml /app/config.yaml
COPY --from=build --chown=nonroot:nonroot /app/data /app/data
USER nonroot:nonroot
EXPOSE 8080
VOLUME ["/app/data"]
ENTRYPOINT ["/usr/local/bin/ai-gateway"]
CMD ["start", "--config", "/app/config.yaml"]
