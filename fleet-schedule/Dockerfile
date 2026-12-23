# The long number is the image's fingerprint. It makes sure you always get this exact image.
FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /fleet-schedule . && mkdir /data

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /fleet-schedule /fleet-schedule
COPY --from=build /data /data
# The folder for update locks belongs to root. Every special permission of root is dropped in
# docker-compose.yml.
USER root
LABEL org.opencontainers.image.authors="cmd-archi" \
  org.opencontainers.image.source="https://github.com/cmd-archi/balena-apps-and-blocks"
ENTRYPOINT ["/fleet-schedule"]
