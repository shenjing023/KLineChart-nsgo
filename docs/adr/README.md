# 架构决策记录

日期为最初决策时间。保留原编号和文件名，正文注明后续替换的实现。宿主接入见 [INTEGRATION](../INTEGRATION.md)，性能数据见 [PERFORMANCE](../PERFORMANCE.md)。

## 模块与公开接口

- [ADR-0001 算法与界面分层](0001-pure-go-chartcore-separation.md)
- [ADR-0006 图表与宿主的职责边界](0006-non-bloat-host-boundary.md)
- [ADR-0013 公开 API 与插件边界](0013-public-api-boundary.md)
- [ADR-0014 共享值类型、指标工厂与写时复制撤销](0014-model-leaf-single-factory-and-cow-undo.md)

## 数据、坐标与计算

- [ADR-0002 等距时间轴与数据锚点](0002-ordinal-x-axis-and-timestamp-anchoring.md)
- [ADR-0004 引擎线程与异步回调](0004-single-thread-nsgo-and-untracked-dynamic.md)
- [ADR-0008 模块版本与覆盖层文档版本](0008-refactor-scope-and-overlay-document-schema.md)
- [ADR-0009 分块列式存储与区间汇总](0009-chunked-soa-and-lod-pyramid.md)
- [ADR-0010 同步指标计算图与增量更新](0010-unified-compute-dag.md)

## 绘制、交互与验收

- [ADR-0003 分层绘制与末根更新](0003-layered-canvas-pan-slab-and-tail-fast-path.md)
- [ADR-0005 离屏导出与早期画线文档](0005-zero-cgo-offscreen-export-and-v1-json.md)
- [ADR-0007 悬停反馈与持久画线分离](0007-hover-overlay-layer.md)
- [ADR-0011 帧快照与共享绘制流程](0011-frame-state-signals-and-single-track-render.md)
- [ADR-0012 工具、手势与覆盖层插件](0012-orthogonal-hsm-and-overlay-plugins.md)
- [ADR-0015 性能优化的正确性与验收条件](0015-measured-performance-candidate.md)

## 新增记录

变更依赖方向、公开 API 冻结策略、坐标模型、渲染分层、持久化格式、平台承诺或性能门槛，或新增直接依赖时，随变更新增 `NNNN-kebab-case.md` 并更新索引。写明背景、决策、后果与权衡、代码落点。替代原有决策时，在旧记录中注明新编号。
