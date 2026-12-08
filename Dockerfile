FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/poller ./cmd/poller

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/poller /usr/local/bin/poller
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/poller"]
