# 快照库迁移

仅在旧快照需要迁移时添加 SQL 文件，例如 `v0.1.0.sql`，并更新 `minSnapshotVersion`。
文件名表示迁移后的版本。框架负责事务和更新 `snapshot_meta.version`。
不要在脚本中提交事务、改版本、挂载其他文件或修改日志模式。迁移后的表定义必须通过 `snapshot.sql` 校验。详见后端维护文档第 24.5 节。
