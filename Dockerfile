FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web web
COPY data data
RUN go vet ./... && go test ./...
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /codenames-teams .

FROM scratch
COPY --from=build /codenames-teams /codenames-teams
# More card sets can be added in /data (words/*.txt, pictures/<id>/), as a volume or in an image on top of this one.
ENV DATA_DIRS=/data
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/codenames-teams"]
