# The images GPUWorks offers for compute containers, one stage each:
#   ssh   Ubuntu with sshd and everyday tools
#   code  ssh plus code-server, VS Code in the browser
#   torch ssh plus PyTorch (CUDA 12.9) and JupyterLab; amd64 only
# README.md says how to build and what they promise. No GPU driver is
# installed: the container runtime brings the node's.
ARG BASE_IMAGE=ubuntu:24.04

# This repository's LICENSE: --build-context licence=<directory that has it>.
FROM scratch AS licence

# What the three have in common. The licences go in last, so that a word
# changed in them does not build PyTorch's layers again.
FROM ${BASE_IMAGE} AS base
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

FROM base AS ssh
COPY --from=licence LICENSE /usr/share/doc/gpuworks-container/
COPY NOTICE /usr/share/doc/gpuworks-container/

FROM base AS code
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
COPY --from=licence LICENSE /usr/share/doc/gpuworks-container/
COPY NOTICE /usr/share/doc/gpuworks-container/
EXPOSE 8080
CMD ["/usr/local/bin/gpuworks-code-server"]

FROM base AS torch
ARG APT_MIRROR=
ARG PIP_INDEX_URL=https://pypi.org/simple
ARG TORCH_WHEELS=https://download.pytorch.org/whl/cu129
# pip reads these; a stalled download of a large wheel is common.
ARG PIP_DEFAULT_TIMEOUT=120
ARG PIP_RETRIES=10
ENV VIRTUAL_ENV=/opt/venv PATH=/opt/venv/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
RUN python3 -m venv /opt/venv
# The CUDA packages torch 2.13.0 asks for, over several layers of less than
# 1 GB each, so that a broken download costs little. pip check below finds a
# version that no longer fits.
RUN pip install --no-cache-dir --no-deps -i "$PIP_INDEX_URL" \
    nvidia-cudnn-cu12==9.20.0.48
RUN pip install --no-cache-dir --no-deps -i "$PIP_INDEX_URL" \
    nvidia-cublas-cu12==12.9.1.4 \
    nvidia-cufft-cu12==11.4.1.4
RUN pip install --no-cache-dir --no-deps -i "$PIP_INDEX_URL" \
    nvidia-cusparse-cu12==12.5.10.65 \
    nvidia-cusolver-cu12==11.7.5.82
RUN pip install --no-cache-dir --no-deps -i "$PIP_INDEX_URL" \
    nvidia-nccl-cu12==2.29.7 \
    nvidia-cusparselt-cu12==0.8.1 \
    nvidia-nvshmem-cu12==3.4.5 \
    nvidia-cuda-nvrtc-cu12==12.9.86 \
    nvidia-curand-cu12==10.3.10.19 \
    nvidia-nvjitlink-cu12==12.9.86 \
    nvidia-cuda-cupti-cu12==12.9.79 \
    nvidia-cuda-runtime-cu12==12.9.79 \
    nvidia-cufile-cu12==1.14.1.1 \
    nvidia-nvtx-cu12==12.9.79 \
    cuda-toolkit==12.9.1
RUN pip install --no-cache-dir -i "$PIP_INDEX_URL" triton==3.7.1 numpy==2.5.5 pillow==13.0.0 sympy==1.14.0 networkx==3.7
# TORCH_WHEELS may be a mirror; the digests are those of PyTorch's own files.
RUN pip install --no-cache-dir -i "$PIP_INDEX_URL" \
    "torch @ $TORCH_WHEELS/torch-2.13.0%2Bcu129-cp312-cp312-manylinux_2_28_x86_64.whl#sha256=df28741fcd89e3da7cce2d48cbe5299d6732d510ac20f5d422d0b85edf18c327" \
    "torchvision @ $TORCH_WHEELS/torchvision-0.28.0%2Bcu129-cp312-cp312-manylinux_2_28_x86_64.whl#sha256=909365f448f66daece26fcb827bbeec1c6f9b4934a2de232d1e95244baa5335b"
RUN pip install --no-cache-dir -i "$PIP_INDEX_URL" jupyterlab==4.7.0 ipywidgets && pip check
# torch.compile and packages without a wheel build C and C++ code.
RUN set -eux; \
    src=/etc/apt/sources.list.d/ubuntu.sources; \
    cp "$src" /tmp/sources; \
    if [ -n "$APT_MIRROR" ]; then \
        sed -i -E "s#http://(archive|security|ports)\.ubuntu\.com#http://$APT_MIRROR#g" "$src"; \
    fi; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends gcc g++ make libc6-dev python3-dev; \
    rm -rf /var/lib/apt/lists/*; \
    mv /tmp/sources "$src"
COPY jupyter_server_config.py /etc/jupyter/jupyter_server_config.py
COPY --chmod=0755 gpuworks-jupyterlab /usr/local/bin/gpuworks-jupyterlab
COPY --from=licence LICENSE /usr/share/doc/gpuworks-container/
COPY NOTICE /usr/share/doc/gpuworks-container/
EXPOSE 8888
CMD ["/usr/local/bin/gpuworks-jupyterlab"]
