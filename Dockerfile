FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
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
