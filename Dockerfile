# Build:
#   docker build --build-arg VERSION=0.1.1 -t master-server .
#   docker build --build-arg TAGS=nomongo -t master-server:nomongo .
# See docs/deployment.md.

FROM golang:1.27 AS build
ARG VERSION=dev
ARG TAGS=
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -tags "${TAGS}" -trimpath \
    -ldflags "-s -w -X github.com/jbltx/master-server/cmd.buildVersion=${VERSION}" \
    -o /out/master-server .

# Static, non-root (uid 65532), with CA certificates for MongoDB over TLS.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/master-server /usr/local/bin/master-server
# Without -c, the binary writes a default config under $HOME
# (/home/nonroot/.master-server) on first start, with database.driver empty,
# so a database URL selects mongo. MASTERSERVER_* variables override it; for
# MongoDB set MASTERSERVER_DATABASE_DRIVER=mongo too, so that an older file
# that says memory does not win.
# Mount a file and pass -c to use your own.
EXPOSE 27010/udp
ENTRYPOINT ["/usr/local/bin/master-server"]
