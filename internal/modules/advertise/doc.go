// Package advertise 实现 AdvertisementController 的广告转化与统计上报契约。
//
// 官方写 tbl_game_adver / tbl_ads_info 两套管理库; 本服单机部署用一张
// SQLite 表按 kind 区分, 只保留最近 maxRows 行, 不参与游戏经济。
package advertise
