# Qwen4-35B-A3B FP8 on one P800 OAM

This recipe packages an optional schema 3 catalog archive (`qwen4-oam.tgz`,
`source: user`) for model `qwen/qwen4-35b-a3b` and spec
`fp8-vllm-kunlun-oam-qwen4-single-card`. It requires one 96 GiB P800 OAM
running Docker with the SWR XRE 5.0.21.46 vLLM 0.25.1 `r4` image.
The profile uses FP16 compute, TP1, PP1 and MTP3 with one active sequence.

## Image and digest verification

- **Image**: `swr.cn-southwest-2.myhuaweicloud.com/gpuworks/gpuworks-runner:xre5.0.21.46-vllm0.25.1-r4`
- **OCI manifest digest**: `sha256:4e0e0e9d14272f0a47f70a2cb012d36c7c57c8c96aef2cd92dc6c90d4c9d994a`
  (verified on internal registry; **pending Huawei SWR mirror publication**).
- **Compatibility note**: `r4` is a `0.02 MiB` single-layer superset of `r3`
  with opt-in runtime perf hooks that stay disabled by default unless
  `ENABLE_KUNLUN_PERF_PATCHES=1` is explicitly set. See the
  [xre runner image notes](../../runner-images/xre/README.md).

## Build and import

From the GPUWorks source root, pack the catalog and upload `qwen4-oam.tgz`
under **Inference templates → Import** (schema 3).

```sh
go run ./cmd/gpuworks-pack-catalog --catalog build/inference-templates/kunlun-qwen4-oam/catalog --output qwen4-oam.tgz
```

## Verification status

**Schema- and placement-verified only (simulated OAM nodes); live P800 OAM
hardware verification is pending.** Confirm startup, MTP3 graph capture, and
correct streaming output with the pinned `r4` image and checkpoint on a target
96 GiB P800 OAM host before production use.
