# The images GPUWorks offers for compute containers, one stage each:
#   ssh   Ubuntu with sshd and everyday tools
#   code  ssh plus code-server, VS Code in the browser
# README.md says how to build and what they promise. No GPU driver is
# installed: the container runtime brings the node's.
ARG BASE_IMAGE=ubuntu:24.04

FROM ${BASE_IMAGE} AS ssh
ARG APT_MIRROR=
ENV LANG=C.UTF-8 \
    NVIDIA_DRIVER_CAPABILITIES=compute,utility \
    HF_HOME=/workspace/.cache/huggingface \
    MODELSCOPE_CACHE=/workspace/.cache/modelscope \
    PIP_CACHE_DIR=/workspace/.cache/pip \
    CONDA_PKGS_DIRS=/workspace/.cache/conda
RUN set -eux; \
    src=/etc/apt/sources.list.d/ubuntu.sources; \
    cp "$src" /tmp/sources; \
    if [ -n "$APT_MIRROR" ]; then \
        sed -i -E "s#http://(archive|security|ports)\.ubuntu\.com#http://$APT_MIRROR#g" "$src"; \
    fi; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        openssh-server tini ca-certificates curl wget git tmux vim less htop rsync unzip \
        iproute2 procps python3 python3-pip python3-venv; \
    rm -rf /var/lib/apt/lists/*; \
    mv /tmp/sources "$src"; \
    rm -f /etc/ssh/ssh_host_*
COPY sshd.conf /etc/ssh/sshd_config.d/gpuworks.conf
COPY --chmod=0755 gpuworks-container /usr/local/bin/gpuworks-container
WORKDIR /workspace
EXPOSE 22
ENTRYPOINT ["/usr/bin/tini", "-g", "--", "/usr/local/bin/gpuworks-container"]

FROM ssh AS code
ARG TARGETARCH
ARG CODE_SERVER_VERSION=4.146.0
ARG CODE_SERVER_SHA256_AMD64=e4825ae7afb441dfa63a4f579c121569de7c7958d2f35c3d18d803c8a3c7018f
ARG CODE_SERVER_SHA256_ARM64=485d87c3c8df5978a89419d4fed0b3e0604a9b203bd177c7effa47bf21055a97
ARG CODE_SERVER_URL=https://github.com/coder/code-server/releases/download
RUN set -eux; \
    case "$TARGETARCH" in \
        amd64) sha="$CODE_SERVER_SHA256_AMD64" ;; \
        arm64) sha="$CODE_SERVER_SHA256_ARM64" ;; \
    esac; \
    curl -fsSL --retry 5 -o /tmp/code-server.deb \
        "$CODE_SERVER_URL/v$CODE_SERVER_VERSION/code-server_${CODE_SERVER_VERSION}_$TARGETARCH.deb"; \
    echo "$sha  /tmp/code-server.deb" | sha256sum -c -; \
    dpkg -i /tmp/code-server.deb; \
    rm /tmp/code-server.deb
COPY --chmod=0755 gpuworks-code-server /usr/local/bin/gpuworks-code-server
EXPOSE 8080
CMD ["/usr/local/bin/gpuworks-code-server"]
