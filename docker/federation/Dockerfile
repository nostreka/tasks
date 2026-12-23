FROM golang:1.27.5-bookworm AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -tags kit_posthog_disabled -o /out/ntsk ./cmd/ntsk

FROM debian:bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends bash ca-certificates curl jq \
 && rm -rf /var/lib/apt/lists/*

COPY --from=build /out/ntsk /usr/local/bin/ntsk
COPY docker/federation/runner.sh /usr/local/bin/federation-smoke

ENTRYPOINT ["/usr/local/bin/ntsk"]
