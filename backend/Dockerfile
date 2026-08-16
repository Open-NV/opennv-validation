FROM golang:1.25-alpine AS build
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
