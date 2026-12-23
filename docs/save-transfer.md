# 存档导入与导出

`ff-go-save` v3 是 Go 后端维护的可移植 ZIP 格式。Android 启动器中的 **本地存档** 使用系统文件选择器，可在设备上直接导出和导入。

## 存档包含的内容

| ZIP 条目 | 内容 |
| --- | --- |
| `manifest.json` | 格式版本、创建时间、文件大小及 SHA-256 |
| `account/account.json` | 账号存档槽位、活跃槽位及角色标识 |
| `account/progress.json` | 角色名称和创建时间、钱包余额、邮件、领奖凭据和本地消息投递状态 |
| `roles/<roleId>/save.json` | 每个已占用槽位的角色进度及存放在角色档中的业务状态 |

凭据、协议密钥、第三方支付记录、完整钱包历史和独立的对战房间等运行状态属于原安装。备份时会清理已知会话字段。还原到另一安装时，由目标账号决定归属，已有目标槽位保留其本机角色 ID，空槽为传入角色分配本机 ID。钱包和邮箱随角色重映射。

导入会替换目标账号的被备份内容，未包含的原有槽位会被清空。服务先校验版本、路径、大小、哈希及归属，再生成导入前备份，在一个 SQLite 事务内还原。地皮竞价与退款记录跟随目标角色编号。已存放在本机的旧版 v2 命名备份仍可还原。

## 回环 HTTP 接口

Android 单机包已启用 ZIP 接口，端口为 7901。主机可用 `FF_SINGLE_PLAYER=1` 和 `FF_HTTP_ADDR=127.0.0.1:8080` 启动后调用。请求须显式指定本机账号 ID。导出响应的 `X-Save-SHA256` 可随文件保存，导入时可带同一值校验整个 ZIP。

```bash
curl -f -X POST -H 'uuid: SOURCE_ACCOUNT' \
  http://127.0.0.1:8080/api/v5/save_export_archive -o save.zip

curl -f -H 'uuid: TARGET_ACCOUNT' -H 'Content-Type: application/zip' \
  --data-binary @save.zip http://127.0.0.1:8080/api/v5/save_import_archive
```

导入成功返回 JSON，包含恢复的角色数和导入前备份名。格式与限制见 [存档模块源码](../internal/modules/savetransfer/doc.go)。
