# Project extension overlays

Files in this directory are **project extensions**, not official APK/hotupdate
or official backend static tables. They contain only data that cannot be
derived from official static sources or official captures:

- `biwu/content.json`: roster/sects/titles/rewards and constants; `notice` is
  restored from official PHP `FightController2::getFightNotice`.
- `common/spend.json`: project action whitelist and cumulative tiers
  (official `SpendPlan.php` reads Options `*_plan_conf`).
- `contentfill/activities.json`: project 20-entry activity entry list.
- `contentfill/festival_gifts.json`: key/orig reconciliation for official
  `NewShouChongLayer`/`LeiJiChongZhiLayer` reward lists; names/icons/counts
  come from official Lua + `activity/shoplist.lua`.
- `festival/goods.json`: catalog/store selection ID list; row values come
  from official `activity/shoplist.lua` and `store/shoplist.lua`.
- `inheritskin/content.json`: inheritance/wash/skills/task sections; `themes`
  and `props` come from official `contentConfiguration.json` / `propMap.lua`.
- `miscextra/boards.json`: money/yueli descriptor tables; `kongfuDesc` comes
  from official client `kongfuDesc.lua`.
- `miscsystems/miscsystems.json`: non-captured sections (mask/pay/guanzhi/
  youxia/breakthrough/npc/goods/shopGoods/privilege) and the project
  `needSecurities=1` default; viewing-hall `viewRewards/viewRules/coolDown`
  come from official `captures/viewing.json`.
 - `tasksystem/config.json`: activity display fields (name/detailTime/
  detailDesc/start/end); tasks/tiers/gifts/static activity fields come from
  official `limitedTimeExperience/limitedTimeGfit/limitedTimeGfitPZ/limitedTimeActivity`.
- `shop/catalog.json`: project aggregation catalog (254 entries with project
  tags/old prices); official store/limit_package/privilege captures and
  shoplists cover part of the values, but aggregation and tag rules are project
  extensions.

`contentgen -check` regenerates snapshots by combining official sources and
these overlays; `gaps.json` records each snapshot's provenance category
(`official_restore` / `project_extension` / `static_gap`).
