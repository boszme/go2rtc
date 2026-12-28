# Official image with FFmpeg and the web interface, only the go2rtc binary is replaced
ARG UPSTREAM_VERSION=1.11.0
FROM alexxit/go2rtc:${UPSTREAM_VERSION}

ARG BUILD_VERSION
ARG TARGETARCH
ADD --chmod=755 https://github.com/boszme/go2rtc/releases/download/${BUILD_VERSION}/go2rtc_linux_${TARGETARCH} /usr/local/bin/go2rtc
