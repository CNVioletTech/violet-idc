#!/bin/bash

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/../.."

echo "============================================"
echo "运行 handler + service 测试"
echo "============================================"

TMP_LOG="$(mktemp)"
set +e
go test -json ./biz/handler/... ./biz/service/... 2>&1 | tee "$TMP_LOG"
TEST_STATUS=${PIPESTATUS[0]}
set -e

if command -v python3 >/dev/null 2>&1; then
  python3 - <<'PY' "$TMP_LOG"
import json
import sys

log_path = sys.argv[1]
total = passed = failed = skipped = 0
failed_tests = []
skipped_tests = []
failed_packages = set()

with open(log_path, "r", encoding="utf-8", errors="ignore") as f:
    for line in f:
        line = line.strip()
        if not line or line[0] != "{":
            continue
        try:
            evt = json.loads(line)
        except json.JSONDecodeError:
            continue
        action = evt.get("Action")
        test = evt.get("Test")
        pkg = evt.get("Package", "")
        if action == "run" and test:
            total += 1
        elif action == "pass" and test:
            passed += 1
        elif action == "fail" and test:
            failed += 1
            failed_tests.append((pkg, test))
        elif action == "skip" and test:
            skipped += 1
            skipped_tests.append((pkg, test))
        elif action == "fail" and not test and pkg:
            failed_packages.add(pkg)

print("\n============================================")
print("测试统计")
print("============================================")
print(f"总数: {total}  通过: {passed}  失败: {failed}  跳过: {skipped}")

if failed_tests:
    print("\n失败用例列表（接口测试）:")
    for pkg, test in failed_tests:
        print(f"- {pkg} :: {test}")
elif failed_packages:
    print("\n存在包级失败（未定位到具体测试函数）:")
    for pkg in sorted(failed_packages):
        print(f"- {pkg}")
else:
    print("\n无失败用例")

if skipped_tests:
    print("\n跳过用例列表:")
    for pkg, test in skipped_tests:
        print(f"- {pkg} :: {test}")
PY
else
  echo ""
  echo "未检测到 python3，无法输出统计与失败用例列表。"
fi

rm -f "$TMP_LOG"
exit "$TEST_STATUS"
