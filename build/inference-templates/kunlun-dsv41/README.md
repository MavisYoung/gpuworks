# DeepSeek V4.1 Flash 1017 on P800 OAM

This directory provides an optional schema 3 catalog package (`source: user`)
for model `baidu-aicapx/deepseek-v4.1-flash-1017-w4a8-int4-dynamic` and spec
`w4a8-sglang-kunlun-oam-tp8-dspark-512k`, uploaded manually under
**Inference templates → Import**. Importing preserves unrelated site edits
and leaves the official catalog unchanged.

## Image and digest verification

Use the SWR image
`swr.cn-southwest-2.myhuaweicloud.com/gpuworks/gpuworks-runner:xre5.49.0.0-sglang0.5.22-r2`
(SGLang 0.5.22, Kunlun plugin `9c8b5d82`, XRE 5.49.0.0, plus the `0.01 MiB`
single-layer opt-in `sglang-kunlun-fixes` runtime hooks from PR #1459). It
supplies the Kunlun serve entry point and hooks for serialized device
initialization, synchronous weight copies, vision, and guarded low-ratio
prefill/decode paths. The installer does not distribute the image.

- **OCI manifest digest**: `sha256:9e8cec0996fe94ddfa4708fb66be188a560c1a1fc2de5e1340ac69196b718f02`
- **Publication status**: verified on internal registry (`0.01 MiB` delta over
  `r1`); **pending Huawei SWR mirror publication**. Once mirrored to SWR,
  verify unauthenticated OCI v2 manifest `GET` and config/layer blob `HEAD`
  and confirm the pulled digest matches before deployment. This image is not
  yet tracked in `build/runner-images/matrix.yaml`. On a site with an existing
  profile, select the SWR `r2` image explicitly.

Register the `baidu-aicapx` W4A8 INT4 Dynamic directory as local model
`DeepSeek-V4.1-Flash-1017-W4A8-INT4-Dynamic`. Select that local copy and one
node with eight free 96 GiB P800 OAM cards. Check the selected non-loopback
collective interface in preview.

## Preset configuration

The unified long-context preset configures:

- **CLI flags**: `--context-length 524288`, `--kv-cache-dtype int8`,
  `--chunked-prefill-size 8192`, `--mem-fraction-static 0.72` (avoiding
  transient 1,024 MiB attention output OOMs observed at `0.78 / 16384` above
  100K tokens), `--cuda-graph-max-bs-decode 64`, `--max-running-requests 128`,
  `--stream-interval 4`, 64-thread loading, and 64 SWA prefix tails.
- **Native `r2` runtime perf hooks**: `ENABLE_KUNLUN_SGLANG_PERF_PATCHES=1`,
  `KL_SGL_FUSED_LOW_RATIO_DECODE_ONLY=1`, `KL_SGL_LOW_RATIO_MULTI_STREAM=1`,
  `SGLANG_OPT_USE_MULTI_STREAM_OVERLAP=1`,
  `SGLANG_OPT_USE_FUSED_LOW_RATIO_COMPRESS=1`,
  `SGLANG_DISABLE_CONSECUTIVE_PREFILL_OVERLAP=1`,
  `SGLANG_KUNLUN_SPLIT_NUMA_AFFINITY=1`, and `BKCL_SKIP_STREAM_SYNC=1`.

## Verification record (8× 96 GiB P800 OAM, 2026-12-28)

Verified natively on single-node 8× 96 GiB P800 OAM with
`xre5.49.0.0-sglang0.5.22-r2` (zero bind-mount, matching the `model.yaml`
preset above):

- **Metric definitions**: single-user decode interactivity (`tok/s/u`) is
  derived from observed `TPOT` (`1000 / TPOT(ms)`, excludes TTFT, and is
  distinct from wall-clock aggregate throughput divided by concurrency);
  `agg tok/s` is wall-clock window aggregate output throughput; `accept_len`
  is the engine-reported mean accepted tokens per speculative step (not the
  chunk-derived ratio).
- **Concurrency throughput sweep** (native `r2`, zero bind-mount):
  - `C=1`: derived single-user decode interactivity `102.18 tok/s/u`
    (`TPOT = 9.79 ms`, `TTFT = 300.2 ms`); wall-clock aggregate output
    `90.43 agg tok/s`.
  - `C=32`: wall-clock aggregate output `414.22 agg tok/s`
    (engine-reported `accept_len = 2.96`).
  - `C=64`: wall-clock aggregate output `668.88 agg tok/s`
    (engine-reported `accept_len = 2.98`).
- **Long-context & prefix-cache sweep**: `0` OOM and `4/4` needle recall PASS
  at `100,942`, `201,722`, `403,197`, and `488,184` tokens. At `488,184`
  tokens: cold prefill `324.7 s` (`1,503.7 tok/s`), post-prefill decode
  `55.6 tok/s`, warm prefix-cache `2.81 s` (`115.68×` speedup).
- **Functional & stability gates**: `4/4` strict gates PASS.
- **KV cache precision trade-off (speculative acceptance length)**: on the
  320-word prompt / 256-token output sampled (`temperature=0.6`) sweep, the
  engine Prometheus counter `sglang:spec_accept_length` measured `2.815` on
  BF16 KV cache versus `2.443` on INT8 KV cache. For short/medium-context
  workloads prioritizing maximum sampled speculative acceptance length,
  `--kv-cache-dtype bfloat16` can be selected instead of `int8`.

## Build and import

To build an importable schema 3 catalog package, run from the repository root
and import the resulting package under **Inference templates → Import**.

```sh
go run ./cmd/gpuworks-pack-catalog --catalog build/inference-templates/kunlun-dsv41/catalog --output /tmp/deepseek-v41-oam-web.tgz
```
