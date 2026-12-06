FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go *.html ./
COPY plugins ./plugins
COPY internal ./internal
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /out/dashboard .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates
COPY --from=build /out/dashboard /usr/local/bin/dashboard
EXPOSE 8080
ENTRYPOINT ["dashboard"]
CMD ["-config", "/data/config.yaml"]
