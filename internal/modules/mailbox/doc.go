// Package mailbox 承接 fz_api/mailbox.py 的江湖邮驿（邮箱）域。
//
// # 邮件账的归属
//
// Python 把邮件存在 `work/mailbox_state.json` —— 一个**角色级**状态文件
// （`fz_api/scopes.py` 的 ROLE_FILES），并不在客户端角色存档里。这里照同样
// 的归属用 mailbox_state 记录 next_id 和 currencyVersion，每封邮件写入
// mailbox_messages。客户端上传存档不会覆盖邮件的已读和已领状态。
// 游戏通知先写入 mailbox_notices，再与邮件一同提交投递状态。打开邮箱时会重试
// 收件人尚未投递的通知，每次最多 16 条。邮件删除或过期后，通知记录仍保留，防止重复投递。
//
// # 附件发放
//
// 客户端 `MailBoxModel:receiveReward` 对 new_currencys 只弹字、不加钱，所以
// 货币必须服务端真发；Python 也只在服务端发货币，物品由客户端本地入包。
// 本移植把可核对的附件都记进服务端账：
//
//   - new_currencys：元宝（wallet.AccountCurrency）走 wallet.Ledger 的账号级
//     账本，其余币种写角色档顶层字段（与 economy 模块一致）；
//   - loc_items / net_items：写角色档物品容器（roledata.AddItem）；
//   - loc_attrs：写角色档顶层属性字段（pot/exp/...，整数）；
//   - title_items：后端没有称号账本，Python 也只下发附件让客户端落账，
//     这里同样只下发，不伪造称号。
//
// 领取是「发放 → 记账 → 标记已领取」：物品/属性/角色级货币在同一个
// roledata.Update 里原子写入，并在同一份存档里写 _mailboxClaims 领取记录；
// 元宝用 mailbox:<account>:<user>:<mail>:yuanbao 固定幂等键。因此重复领取
// 只回空附件（Python 契约），「已发放但标记失败」的重试也不会二次发放。
// 任何一步失败都不标记已领取，客户端可以安全重试。
//
// # 与 Python 的已知差异
//
//   - 服务端没有客户端内容表（store/storeItem.lua、Items.lua、
//     monetarymanagement.lua），所以 mail 里出现的 itemId 原样使用，
//     不做商品键（300xxx）→ 真 itemId 的归一。内置种子邮件里的 id 都是
//     Python 里已经在用的真 itemId/币种键，不发散到商品键。
//
//   - SYSTEM_MAILS 的“名士开通赠礼”没有移植：Python 只在
//     shop_store.privilege_expired（月卡有效期）为真时才补发，
//     而 shop_store 域尚未进 Go 仓库。缺失依赖时 Python 自己也是 `continue`，
//     所以这里不补发任何系统邮件（不会白送，也不会报错）。
//
//   - Python `ctx.ok` 会给每个 dict 应答补一个会话级自增 dataVer；
//     邮箱客户端不读它（`EmailSystemModel` 只解析 errcode/data/rand_t），
//     这里不伪造该字段。
//
//   - Python 用模块级锁把整个邮箱串行化；这里靠 roledata.Update 的按角色
//     串行化 + 存档内领取记录 + 钱包幂等键达到同样的“不重复发放”效果，
//     没有进程级全局锁。
//
//   - `_mailboxClaims` 记在角色档里，客户端上传存档会整体替换该档
//     （与 economy 的 `_economyGrants` 同一取舍）。它只兜“已发放、邮件还没
//     标成已领取”这一小段失败窗口；正常领取完成后邮件行本身就是权威状态，
//     存档被替换也不会导致重复发放。
package mailbox
