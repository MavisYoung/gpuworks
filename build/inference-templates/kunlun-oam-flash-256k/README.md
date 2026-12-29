# 八卡 P800 OAM 的 Flash 档

本目录提供可选 schema 3 导入包（2 个模型、4 个规格）。可用 `go run ./cmd/gpuworks-pack-catalog --catalog build/inference-templates/kunlun-oam-flash-256k/catalog --output /tmp/oam-flash.tgz` 生成导入包，在**推理模板 → 导入**上传。各档均使用 Docker、八张 96 GiB OAM、总 TP8/PP1 和 16 GiB 共享内存。以下性能记录均来自单机八卡。

## 镜像与摘要（Qwen3.8-Flash-Next）

两个 Qwen3.8-Flash-Next 规格均使用原生镜像 `swr.cn-southwest-2.myhuaweicloud.com/gpuworks/gpuworks-runner:xre5.0.21.46-vllm0.25.1-r4`（内部制品库已验证 OCI manifest 摘要为 `sha256:4e0e0e9d14272f0a47f70a2cb012d36c7c57c8c96aef2cd92dc6c90d4c9d994a`，**华为云 SWR 镜像同步尚待完成**；同步后须核对摘要与无凭据拉取）。两档均保留 `--no-enable-prefix-caching`（真机已确认：在 `r3`/`r4` 上开启前缀缓存会触发 `SHORT_CONV` 断言）。

## 运行 Qwen3.8-Flash-Next

在模型卡选择以下任一单机八卡原生 `r4` 规格，配已就位的本地 BF16 权重（revision `de4b8e4d43b917e7706784d8bb445c9af86a3540`）和一台有八张空闲 96 GiB OAM 的 Docker 节点：

- **Non-MTP 分段图档**（`bf16-vllm-kunlun-oam-tp8-piecewise-r4`）：`PIECEWISE` `[1, 2, 4, 8, 16, 32]`，启用已验证的 `r4` 运行时性能钩子（`Q38_DISABLE_QSA=1`、`ENABLE_KUNLUN_PERF_PATCHES=1`、`KL_OPT_KL_LINEAR=0`、`KL_OPT_KL_LMHEAD=0`、`KL_OPT_FUSED_MOE_DECODE=1`、`KL_OPT_LOCAL_ARGMAX=1`、`KL_OPT_MERGED_GDN_PROJ=0`、`KL_OPT_FUSED_SNR=1`、`KL_OPT_DIRECT_RMS_GATED=1`、`KL_OPT_PACKED_GDN=0`、`KL_OPT_ZERO_ALLOC_NORM=1`、`KL_OPT_FAST_EXP=1`、`BKCL_SKIP_STREAM_SYNC=0`）。
- **原生 MTP3 档**（`bf16-vllm-kunlun-oam-tp8-mtp3-r4`）：在上述环境变量基础上追加 `KL_OPT_MTP_VERIFIER=1`、`KL_OPT_MTP_FULL_GRAPH=0`，配置 `--speculative-config '{"method":"mtp","num_speculative_tokens":3}'` 与 `FULL_AND_PIECEWISE` `[1, 2, 3, 4, 6, 8, 12, 16, 24, 32, 48, 64]`，直接由原生 `r4` 镜像支持，无需定制 `r3-mtp3` 镜像。

### 真机验证记录（2026-12-28，单机 8× 96 GiB P800 OAM，原生 `r4` 零挂载）

下述单用户解码交互速度 `tok/s/u` 由观测 `TPOT` 推导（`1000 / TPOT(ms)`，不含 TTFT，不同于墙钟总吞吐除以并发）；总吞吐 `agg tok/s` 为墙钟窗口观测值；`accept_len` 为引擎上报的投机解码每步平均接受 token 数（非 chunk 推导比例）。两档验证均在零挂载（zero bind-mount）的原生 `xre5.0.21.46-vllm0.25.1-r4` 镜像上完成：

- **Non-MTP（`bf16-vllm-kunlun-oam-tp8-piecewise-r4`）**：`C=1` 推导单用户解码交互速度 `23.64 tok/s/u`（观测 `TPOT = 42.31 ms`）；`C=16` 墙钟总输出 `257.66 agg tok/s`；`C=32` 墙钟总输出 `410.52 agg tok/s`；4/4 严格功能与稳定性门禁全部通过（PASS）。
- **MTP3（`bf16-vllm-kunlun-oam-tp8-mtp3-r4`）**：`C=1` 推导单用户解码交互速度 `38.01 tok/s/u`（观测 `TPOT = 26.31 ms`，引擎上报 `accept_len = 2.45`）；`C=8` 墙钟总输出 `185.64 agg tok/s`；`C=16` 墙钟总输出 `299.42 agg tok/s`（引擎上报 `accept_len = 2.40`）；4/4 严格功能与稳定性门禁全部通过（PASS）。

已安装过的旧用户档位（如 `bf16-vllm-kunlun-oam-tp8-piecewise-r2`）及其部署会保留。确认新部署流式回复正常且无部署引用旧档位后，可在推理模板的规格详情中删除旧档位。需要双机各四卡定制镜像时，可通过[独立模板工具](../kunlun-flash-next-tp8/README.md)绑定已验证的镜像摘要。

## 运行 GLM-5.3-Flash

**运行 GLM-5.3-Flash**（`kunlun-oam-tp8-moe-w8a8-mtp4-256k` 与 `kunlun-oam-tp8-moe-w8a8-mtp4-256k-two-host`）时，将原版 BF16 目录以本地模型 ID `GLM-5.3-Flash-BF16` 登记。模板中的 `registry.example.invalid/gpuworks/glm53-w8a8:v2` 是站点定制镜像占位符：MTP4、聊天模板、图捕获和加载时的 MoE 专家量化依赖站点自备的定制 W8A8 镜像，运维人员须通过站点拉取源规则或在部署表单中替换为带 manifest 摘要（`@sha256:...`）的实际镜像引用。历史单机 8× 96 GiB P800 OAM 现场记录（64 序列槽、每批 8,960 token，8 并发下 80/80 成功，观察总输出 105.01 tok/s，12 并发以上吞吐回落）未保留原始测试日期、输入/输出 token 长度分布及 TTFT/TPOT 分位，相关维度标注为未知，不可直接与受控压测横向比较。双机各四卡档仍待实机验证，两端需准备相同摘要镜像和权重，使用 host-RDMA 网络，并核对设备初始化屏障按每机四个进程运行。262,144 是配置的上下文上限，长文质量仍需验证。
