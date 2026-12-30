# 变更载荷（仅在整理上报参数时读取）

客户端当前 MCP 工具 schema 为准。权限：读取需 `changes:read`，登记需 `changes:write` 和本人账号令牌。核心入参是 `report_changes(service, changes, work_item_id?)`；一次 1–50 项、整个请求不超过 2 MiB。可以省略每项 service 以复用顶层应用，不接受混入其他应用、旧变更 ID、owner、执行状态或内部计划。

下面是示例结构，orders、db、config、分支和配置项都是占位示例，必须替换为用户确认及平台真实声明的值，不直接提交示例。

```json
{
  "service": "orders",
  "changes": [
    {
      "kind": "code",
      "title": "订单备注读写",
      "reference": "feature/order-note",
      "summary": "为订单新增备注的读写与校验",
      "risk_level": "low",
      "rollback_plan": "恢复原版本"
    },
    {
      "kind": "mysql",
      "title": "订单表增加备注字段",
      "sql": {
        "resource_alias": "db",
        "content": "ALTER TABLE orders ADD COLUMN note VARCHAR(64);",
        "max_affected_rows": 100
      }
    },
    {
      "kind": "nacos",
      "title": "调整订单超时",
      "nacos": {
        "resource_alias": "config",
        "data_id": "orders.yaml",
        "group": "DEFAULT_GROUP",
        "format": "yaml",
        "entries": [{"key": "timeout", "action": "set", "value": "30"}]
      }
    }
  ]
}
```

- 通用字段：kind、title；可选 summary、risk_level（low/medium/high）、rollback_plan。服务器新建状态为 draft，不在参数里指定。
- code 的 reference 默认填本需求实际开发的独立源分支。合入公共分支后保留原来源，发布目标按环境策略解析。未提交改动不伪造为已构建 Commit，制品和可信构建证据由构建流程产生。
- mysql 必须使用声明的资源别名，max_affected_rows 为 1–10000。现有引擎支持受限的建表、ADD COLUMN、索引及单表 DML；不支持的 SQL 明确报告，不改写成可执行 SQL或自行在数据库运行。不得伪造 data_sync 或环境执行快照。
- nacos 支持 yaml/properties/json；每项 action 是 set 或 delete，delete 可省略 value。默认 Group 必填，Data ID 可来自环境绑定；执行时环境绑定中的 Data ID/Group 优先。保留原值类型的表达方式，不凭空猜 Namespace、密码或生产地址。
- 关联工作项时顶层增加 work_item_id。默认是待确定交付归属的草稿；不要擅自指定 self/follow。独立草稿不传 delivery_ownership。
- `get_change(service, change_id)` 读取完整内容；`get_work_item_changes(work_item_id)` 读取关联内容。旧 `add_work_item_changes` 仍可批量追加，已有内容由服务端保留，不需要把旧项重交。
## XXL-JOB 定时任务

- `kind: "xxl_job"`，`xxl_job.resource_alias` 为应用已声明的执行器别名。
- `action: "create"` 的 `config` 至少提供 `jobDesc`、`author`、`executorHandler`、`scheduleType`。`CRON` 和 `FIX_RATE` 还需 `scheduleConf`，固定频率用秒数字符串。创建后调度保持停用。`NONE` 仅表示明确手动触发。周期未确认时在原会话提交 `review` 线索，并写明 Handler 与待核对原因。
- `action: "update"` 用 `target_title` 和 `target_handler` 唯一定位已有任务，`config` 只提供修改项。省略字段保留原值，`executorParam: ""` 显式清空。参数不得包含密钥。
- `action: "enable"` 或 `"disable"` 不带 `config`。启用本次新建任务时改用 `created_by_change_id` 引用本次创建变更，并在 `prerequisites` 写入该编号。若需等新版服务，在同一 `prerequisites` 加入实际提供 Handler 的代码变更。

## Elasticsearch 索引及 Mapping

```json
{"kind":"elasticsearch","service":"orders","title":"订单索引字段","elasticsearch":{"resource_alias":"orders_read","fields":[{"path":"items","type":"nested"},{"path":"items.id","type":"long"},{"path":"name","type":"text","analyzer":"standard"}]}}
```

交付目标使用同一应用在各环境的逻辑别名。字段定义来自代码或明确设计，每项 1–256 个字段。只支持追加，禁止以删除、重建或切换别名解决冲突。同一目标合并为一项变更。差异预检后随应用交付，按原执行单核对字段回读凭据。既有人工记录先核实范围和历史回执，不重复登记或自动归档。
