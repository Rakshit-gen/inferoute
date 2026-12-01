# Base images are pinned by digest; bump them deliberately.
FROM golang:1.26.11-bookworm@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52 AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/inferouted ./cmd/inferouted

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/inferouted /inferouted
EXPOSE 8081
ENTRYPOINT ["/inferouted"]
# /etc/secrets/config.json matches where Render's Secret Files feature
# mounts an uploaded file; docker-compose.yml mounts config.docker.json to
# the same path so both deployment paths share one default.
CMD ["-config", "/etc/secrets/config.json"]
