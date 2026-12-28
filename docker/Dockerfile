FROM golang:1.27.5-bookworm AS builder

WORKDIR /build
COPY . .

# the game client, that the program includes
RUN tools/fetch-client.sh

RUN CGO_ENABLED=0 GOARCH=amd64 go build -v -a -tags netgo -ldflags "-w -extldflags \"-static\"" -buildvcs=false -o /usr/local/bin/neper ./cmd/neper

# stars-host, that makes the games and the turns: neper finds it in the PATH
RUN tools/fetch-stars-host.sh /usr/local/bin

FROM debian:bookworm-slim

# gosu drops the privileges of root in the entrypoint
RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		gosu \
		ca-certificates \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd -m -u 1337 -s /bin/bash neper

COPY --from=builder /usr/local/bin/neper /usr/local/bin/neper
COPY --from=builder /usr/local/bin/stars-host /usr/local/bin/stars-host
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

VOLUME /home/neper
WORKDIR /home/neper

EXPOSE 33670

# Runs as root initially, entrypoint drops to neper user after fixing permissions
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
CMD ["serve", "--auto-migrate"]
