# Codegen

## 入口

```bash
make codegen
```

底层脚本：`storage/scripts/generate.sh`

## 生成顺序

1. base proto
2. entity
3. repo
4. service scaffold
5. Hertz 代码
6. migrate 实体列表

## 原则

- generated 文件只通过生成器更新。
- 手写扩展放在非 generated 文件中。
- 新增实体或模块后，先更新 proto，再生成代码。
