#!/usr/bin/env bash
# 核对新控制台产物是哪个版本构建的：make web-assets 与 scripts/dist.sh 复制进 internal/webassets/console 之前调用。
#
#   scripts/check-console-edition.sh <产物目录> <pro|community>
#
# 产物里 import.meta.env 被内联成 {…,VITE_SMART_EDITION:`pro`}（引号可能是 ` " ' 任一种）。
# 失败的三种情况：
#   - 找不到标记：构建时没传 VITE_SMART_EDITION（前端会按商业版处理），或者构建产物结构变了，没法确认；
#   - 不止一个值：vite 不清空 dist，切换 EDITION 后旧版本的文件还留在里面（冒烟时出过一次
#     「商业版后端 + 社区版前端」）；
#   - 值和要的版本不一致。
set -euo pipefail

dir=${1:?用法: $0 <产物目录> <pro|community>}
want=${2:?用法: $0 <产物目录> <pro|community>}

[ -d "${dir}" ] || { echo "!! 新控制台产物目录 ${dir} 不存在" >&2; exit 1; }

found=$(grep -rhoE --include='*.js' "VITE_SMART_EDITION:[\`\"']?[a-z]+" "${dir}" 2>/dev/null |
  sed -E "s/^VITE_SMART_EDITION:[\`\"']?//" | sort -u | tr '\n' ' ' | sed 's/ $//') || true

if [ -z "${found}" ]; then
  echo "!! ${dir} 里找不到 VITE_SMART_EDITION 版本标记，确认不了是哪个版本构建的。" >&2
  echo "   用 VITE_SMART_EDITION=${want} 重新构建新控制台（make web-assets 不加 SKIP_NPM 会自动传）。" >&2
  exit 1
fi
if [ "${found}" != "${want}" ]; then
  echo "!! 新控制台产物的版本是「${found}」，要的是「${want}」。" >&2
  case "${found}" in
    *" "*) echo "   产物里混着不止一个版本的文件：dist 没清空就换了版本重新构建。删掉 ${dir} 后重新构建。" >&2 ;;
    *) echo "   用 VITE_SMART_EDITION=${want} 重新构建新控制台，或者把 EDITION 改成 ${found}。" >&2 ;;
  esac
  exit 1
fi
echo ">> 新控制台产物版本：${found}"
