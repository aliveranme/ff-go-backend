# 官方输入缓存

本目录保存单机包构建所需的官方输入，**不把二进制提交到 Git**：

| 文件 | 来源 | 说明 |
| --- | --- | --- |
| `base.apk` | `http://cdn.xiaohoutiaotiao.com/android/product_fangzhijianghu_guanfang_2.1.02.apk` | 官方 2.1.02 底包；2.1.03 在官方 CDN 返回 404 |
| `hotupdate/<version>-<md5>/updatePackage` | `http://update.xiaohoutiaotiao.com/v1/checkUpdate` 返回的 `cdn` | 官方最新热更新（当前 20591 / `64a20ff3…`） |

## 缓存规则

1. 构建先请求官方 `checkUpdate`（`hotver=0`）。
2. 目标缓存目录存在且 MD5 校验通过 → 直接使用，不重复下载。
3. 不存在或校验失败 → 下载到 `.part`，校验 MD5/大小后原子改名。
4. 构建不访问其他项目目录，也不从其他 checkout 复制资源。

## 校验和

```text
base.apk  size=802,094,437
           sha256=fdb978462e2a77254e57d8aaa2c839b3e4b349df60736725827310011cb08121
hotupdate  version=20591
           md5=64a20ff36b861824eaa5ab986435203d
           size=307,192,155
```

底包大小/哈希以 `tools/build-singleplayer.ps1` 日志和官方 CDN 为准；如果官方
替换了同名底包，重新计算并在本文件补一行说明。

## 命令

```bash
go run ./tools/officialupdate -hotver 0
powershell -ExecutionPolicy Bypass -File tools/build-singleplayer.ps1
```
