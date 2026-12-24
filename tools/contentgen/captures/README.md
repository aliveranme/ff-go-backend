# Official capture fixtures

These files are verbatim copies of official interface captures used as static
generator inputs for unavailable APK/hotupdate/backend tables.

Source: `../main-reverse/analysis/m1/jhserver/data/content/` (official capture
dataset `api_v5_*@20261020*` and protocol probes, captured 2026-10-20).

- `activity.json`: `/api/v5/get_spring_festival_list` — generates
  `festival/assets/activities.json` by removing `remain_time`, `time`,
  `detail_time` from each `payload.data` row.
- `store.json`: `/api/v5/get_store_list_4` — generates `shop/assets/store.json`
  unchanged.
- `limit_package.json`: protocol probe packages — generates
  `shop/assets/limit_package.json` unchanged.
- `privilege.json`: `/api/v5/get_jhms_desc` — generates
  `shop/assets/privilege.json` unchanged.
- `viewing.json`: `/api/v5/get_viewing_hall` and
  `/api/v5/get_viewing_privilege_info` — supplies the viewing-hall sections of
  `miscsystems/assets/miscsystems.json`; non-captured sections live in
  `tools/contentgen/extensions/` and are marked as project extensions.

These captures are not APK/hotupdate/static backend tables. They are official
response snapshots, recorded here so `contentgen -check` can verify the capture
restored snapshots without depending on files outside this repository.
