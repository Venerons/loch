# build image

FROM golang:1.26 AS build

WORKDIR /go/src/app

COPY go.* ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /go/bin/app && \
    strip /go/bin/app

# runtime image

FROM gcr.io/distroless/static-debian12

COPY --from=build /go/bin/app /kira-lang

ENTRYPOINT ["/kira-lang"]
