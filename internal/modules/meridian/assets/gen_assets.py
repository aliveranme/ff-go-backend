"""Generate the meridian module's embedded content snapshots.

Run from anywhere: python internal/modules/meridian/assets/gen_assets.py
Sources (read-only, never at runtime):
  * game-server-109 .../res/HiddenMeridian/*.json   (charts / acupoints / links)
  * client_fz .../res/script/skill/*.lua            (insight tables, skill types)
"""

import json
import os
import sys

sys.path.insert(0, os.path.join('F:/Projects/main-reverse/analysis/m1/jhserver'))
import fz_luatable  # noqa: E402

OFFICIAL = 'F:/Projects/main-reverse/ARCHIVE/unpacked/game-server-109/fzjh.android.app.production/res'
CLIENT = 'F:/Projects/main-reverse/analysis/m1/jhserver/client_fz/res/script'
OUTDIR = os.path.dirname(os.path.abspath(__file__))


def pairlist(value):
    out = []
    for item in value or []:
        if isinstance(item, (list, tuple)) and len(item) >= 2:
            out.append([str(item[0]), int(item[1])])
    return out


def meridian_snapshot():
    charts_raw = json.load(open(os.path.join(OFFICIAL, 'HiddenMeridian', 'MeridianMapConfig.json'), encoding='utf-8'))['玄脉图']
    acupoints_raw = json.load(open(os.path.join(OFFICIAL, 'HiddenMeridian', 'AcupointConfig.json'), encoding='utf-8'))['玄脉图']
    links_raw = json.load(open(os.path.join(OFFICIAL, 'HiddenMeridian', 'MeridianLinkConfig.json'), encoding='utf-8'))['玄络']

    charts = []
    for cid, chart in charts_raw.items():
        grooves = []
        for index in range(1, 100):
            groove = chart.get('groove%d' % index)
            if groove in (None, ''):
                continue
            precondition = [[str(x) for x in entry] for entry in (chart.get('precondition%d' % index) or [])]
            grooves.append({'id': str(groove), 'pre': precondition})
        charts.append({
            'id': str(cid),
            'name': str(chart.get('name') or ''),
            'class': int(chart.get('class') or 0),
            'time': int(chart.get('time') or 0),
            'resource': pairlist(chart.get('resource')),
            'grooves': grooves,
        })
    charts.sort(key=lambda row: (row['class'], row['id']))

    acupoints = []
    for aid, acupoint in acupoints_raw.items():
        acupoints.append({
            'id': str(aid),
            'name': str(acupoint.get('name') or ''),
            'type': int(acupoint.get('type') or 0),
            'class': int(acupoint.get('class') or 0),
            'time': int(acupoint.get('time') or 0),
            'resource': pairlist(acupoint.get('resource')),
        })
    acupoints.sort(key=lambda row: (row['class'], row['id']))

    links = []
    for lid, link in links_raw.items():
        links.append({
            'id': str(lid),
            'name': str(link.get('name') or ''),
            'type': int(link.get('type') or 0),
            'class': int(link.get('class') or 0),
            'resource': pairlist(link.get('resource')),
        })
    links.sort(key=lambda row: (row['class'], row['id']))
    return {'charts': charts, 'acupoints': acupoints, 'links': links}


def insight_snapshot():
    levels_raw = json.load(open(os.path.join(OFFICIAL, 'skill', 'activeZhaoMeditateLevel.json'), encoding='utf-8'))['data']
    levels = []
    for key in sorted(levels_raw, key=lambda value: int(value)):
        row = levels_raw[key]
        levels.append({
            'level': int(key),
            'needTotal': int(row.get('upgradeNeedSkillTotal') or 0),
            'needSkills': [[int(x) for x in group] for group in (row.get('upgradeNeedSkillList') or [])],
            'cost': [[str(pair[0]), int(pair[1])] for pair in (row.get('upgradeCost') or [])],
            'canyeProf': int(row.get('canyeToProficiencyAdd') or 0),
            'powerProf': int(row.get('powerToProficiencyAdd') or 0),
            'canyePower': int(row.get('canyeToPowerAdd') or 0),
            'weeklyLimit': int(row.get('weeklyEnergyLimit') or 0),
        })

    canye_raw = fz_luatable.load_lua_table(os.path.join(CLIENT, 'skill', 'activeZhaoMeditateCanye.lua'))['data']
    canye = {}
    zhao = set()
    for canye_id, row in canye_raw.items():
        canye[str(canye_id)] = {
            'e': int(row.get('toEnergyBase') or 0),
            'p': int(row.get('toProficiencyBase') or 0),
            't': int(row.get('costTimeBase') or 0),
        }
        text = str(canye_id)
        if text.endswith('canye'):
            zhao.add(text[:-5])

    const_raw = fz_luatable.load_lua_table(os.path.join(CLIENT, 'skill', 'activeZhaoMeditateConst.lua'))['data']
    const = {str(key): int(float(row.get('content') or 0)) for key, row in const_raw.items()}

    skill_raw = fz_luatable.load_lua_table(os.path.join(CLIENT, 'skill', 'skill.lua'))['skills']
    skills = {}
    names = {}
    for skill_id, row in skill_raw.items():
        row = row or {}
        classify = str(row.get('wxclassify') or '')
        if classify:
            skills[str(skill_id)] = classify
        name = str(row.get('name') or '')
        if name:
            names[str(skill_id)] = name

    return {'levels': levels, 'canye': canye, 'const': const, 'skills': skills,
            'skillNames': names, 'zhao': sorted(zhao)}


def main():
    os.makedirs(OUTDIR, exist_ok=True)
    for name, payload in (('meridian.json', meridian_snapshot()), ('insight.json', insight_snapshot())):
        path = os.path.join(OUTDIR, name)
        with open(path, 'w', encoding='utf-8') as handle:
            json.dump(payload, handle, ensure_ascii=False, separators=(',', ':'))
        print(name, os.path.getsize(path))


if __name__ == '__main__':
    main()
