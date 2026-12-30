FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -ldflags "-X main.version=$VERSION" -o /shop-api .

FROM alpine:3.23
COPY --from=build /shop-api /shop-api
EXPOSE 8090
CMD ["/shop-api"]
