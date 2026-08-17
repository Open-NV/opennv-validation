FROM golang:1.26.6-alpine@sha256:3889b425f035be855a72fb4755265311293b6d414521f0a519d819df32222d83 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/opennv-validation ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/opennv-validation /opennv-validation
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/opennv-validation"]
