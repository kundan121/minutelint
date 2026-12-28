# Release image, built by GoReleaser from the binary it just built.
# Run it on a repo: docker run --rm -v "${PWD}:/work" ghcr.io/kundan121/minutelint
# For "minutelint fix", add --user "$(id -u):$(id -g)" so it can write the files.
FROM gcr.io/distroless/static-debian12:nonroot
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/minutelint /usr/local/bin/minutelint
COPY LICENSE NOTICE /usr/share/doc/minutelint/
WORKDIR /work
ENTRYPOINT ["/usr/local/bin/minutelint"]
