// Package economy 承接 fz_api/items_currency.py 的货币/服务端物品子集。
//
// 领域边界:
//
//   - 服务端物品表就是角色档里的物品容器 (items/equips/ckitems/storage),
//     由 roledata.Service 读写; 不另建物品表状态文件。
//   - 角色级货币 (yinpiao/mingbi/...) 写在角色档的顶层字段, 与客户端
//     Role.currencyVersion 同源。
//   - 元宝 (wallet.AccountCurrency) 是账号级货币, 真源是 wallet.Ledger;
//     每次变更后把账本余额回写到角色档, 保证客户端存档里的元宝数同步。
//
// 与 fz_api/items_currency.py 的已知差异:
//
//   - 客户端内容表 (store/storeItem.lua、Items.lua、monetarymanagement.lua、
//     Role.lua 的货币名表) 不在服务端仓库里, 因此物品名/商品键别名
//     (canon/aliases) 没有实现 (itemId 原样使用), item limit 统一回
//     DefaultItemLimit (99), 货币 limitNumber 统一回 -1, 错误文案里只出现币种键。
//
//   - Python 的 serverItems 与 localItems 是 items_state.json 里的两份账。
//     这里把"服务端物品表"映射到角色档已有的物品容器, 不另存状态:
//     addItemCount 写角色档, getItemMap 读角色档全部物品堆。
//     代价是 refreshItemMapCache 无法像 Python 那样预置 count=0 的心神道具行,
//     因此只返回现有物品; 客户端查不到的道具按 0 处理。
//
//   - 元宝与角色档不在同一个事务里: 元宝先在钱包落账, 余额再回写角色档。
//     预检查会挡掉可预见的余额不足; 角色档写入失败时已成功的那笔元宝变动
//     不会回滚 (钱包仍是元宝真源)。
//
//   - Python 的 addItemCount 会把 accpoint/characterPoint 转发到拳脚模块。
//     拳脚模块还没有 Go 端口, 这两个 id 走普通物品账 (即与 Python 的
//     服务端物品表分支一致), 不伪造拳脚属性。
//
//   - add_currency_number 的 guajiTask 分支依赖 content_fill 的师门日账,
//     尚未移植, 直接回 errcode 1 (不伪造奖励)。
//
//   - 派遣奖励去重窗口的键记在角色档的 _economyGrants 字段 (addType → unix 秒)。
//     该字段属于服务端账, 客户端不读; 与 Python 的 items_state.grantedAddTypes 等价。
//
//   - Python 对 addItemCount/count 缺失时兜底成 minditem1, 对 add_currency_number
//     的负数扣款失败仍回 errcode 0。这里按官方契约收紧: 缺 itemId/count 回
//     errcode 1; 扣款不足一律回 errcode 1。
package economy
