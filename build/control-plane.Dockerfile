# Control-plane (Go) image.
FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/control-plane ./cmd/control-plane

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/control-plane /control-plane
USER nonroot:nonroot
EXPOSE 8000
ENTRYPOINT ["/control-plane"]
