#!/usr/bin/env bash
# 校验打包进 Release 的核心模型（来源：huggingface.co/TelegramMessenger/TinyASR，
# revision 0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239，sha256 取自 HF LFS 清单）
set -euo pipefail
DIR="${1:?usage: verify-models.sh <models-dir>}"
cd "$DIR"
declare -A WANT=(
  [zh.tzf.gz]=533cd1ccf30fc6f4e0308dfa81f80f0323bacc51a927c1850a24e7a8e176bb59
  [en-ru-uk.tzf.gz]=5215d4e6c90b9c119f1267862d83833ba5b6ea9c28c5df4ebefe4265e26f2f53
  [ja.tzf.gz]=a45ae9ceefd835f445129186d305162ee40a2c7603b2c8bd762e4a51cbb303d7
  [ko.tzf.gz]=90628502ceb88b0d06f7d47a0d01f2a2c5be7ff5df940050c8a58837396a24f0
  [yue.tzf.gz]=8e7cce5aed5c546930259bb7f0eb5073b72194c2a403775b5b30e00c32fec29e
  [silero_vad.onnx.gz]=4f4fd094f7d05a852d037c5c190c91fd2c0b87047f4f788da63ad7322e7fbc13
  [tinylid.bin.gz]=40237963d6012b31ac8a62a3efe887f0a1a1a07ed6dd99bf0b3e48b739029876
  [tinypar.tpar.gz]=cc84c450dd4e4fd84932e09f1e4154cced22ce2026a2e949d26ceeca072a4d50
)
for name in "${!WANT[@]}"; do
  test -s "$name"
  echo "${WANT[$name]}  $name" | sha256sum -c -
done
echo "OK: model weights match pinned sha256"
