FROM golang:1.27.5-bookworm AS builder

WORKDIR /build
COPY . .

# the game client, that the program includes
RUN tools/fetch-client.sh

RUN CGO_ENABLED=0 GOARCH=amd64 go build -v -a -tags netgo -ldflags "-w -extldflags \"-static\"" -buildvcs=false -o /usr/local/bin/neper ./cmd/neper

# stars-host, that makes the games without wine nor stars.exe when NEPER_SERVE_STARS_HOST is set.
# It is a static program. Change its version and its checksum together.
ARG STARS_HOST_VERSION=v2.6k-x64
ARG STARS_HOST_SHA256=ab429d732405f9f1ab03861201b23787a5fea3f8530396c92cfe1afe469e9b69
RUN curl --fail --silent --show-error --location --retry 3 --output /tmp/stars-host.tar.gz \
		"https://github.com/sirgwain/stars/releases/download/${STARS_HOST_VERSION}/stars-host-linux-x64.tar.gz" \
	&& echo "${STARS_HOST_SHA256}  /tmp/stars-host.tar.gz" | sha256sum --check \
	&& tar -xzf /tmp/stars-host.tar.gz -C /usr/local/bin stars-host \
	&& /usr/local/bin/stars-host --version

FROM debian:bookworm-slim

# Install wine with 32-bit support, xvfb, and gosu for privilege dropping
# Enable i386 architecture for 32-bit wine support
# Stars! is a 16-bit Windows 3.1 application, which requires:
# - A 32-bit wine prefix (WINEARCH=win32)
# - The wine32 package for 32-bit/16-bit Windows support
# - Linux kernel with CONFIG_X86_16BIT enabled (host kernel requirement)
RUN dpkg --add-architecture i386 \
	&& apt-get update \
	&& apt-get install -y --no-install-recommends \
		wine \
		wine32 \
		xvfb \
		gosu \
		ca-certificates \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd -m -u 1337 -s /bin/bash neper

# Set environment for 32-bit wine prefix (required for 16-bit apps like Stars!)
ENV WINEARCH=win32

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
