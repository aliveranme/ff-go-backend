// Package payments 实现苹果回执、订单状态、支付日志与测试回执路由。
//
// 支付通道不在本仓库; 缺少外部验单服务时只返回官方失败码, 不伪造发货。
package payments
