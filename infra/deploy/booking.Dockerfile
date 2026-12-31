FROM golang:1.27 AS build
WORKDIR /src
COPY apps/booking/ ./
RUN go vet ./... && go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /booking .

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /booking /booking
USER 65534:65534
ENTRYPOINT ["/booking"]
