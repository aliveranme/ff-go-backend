// Package payments 实现苹果回执、订单状态、支付日志与测试回执路由。
//
// 支付通道不在本仓库; 缺少外部验单服务时只返回官方失败码, 不伪造发货。
// /v1/createOrder 与 /v1/queryOrder (官方 fzjh.pay 独立服务入口) 也挂显式
// 失败信封 (支付服务未配置 / 订单不存在), 不再 404。
package payments
