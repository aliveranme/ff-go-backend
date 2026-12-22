package festival

import (
	"net/http"
	"strings"
)

// 本文件是 78 条官方路由的薄适配层: 解析入参、调用领域方法、写加密应答。

func (m *Module) handleLoginRewardList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.loginRewardList(r.Context(), c) })
}

func (m *Module) handleLoginReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.loginRewardClaim(r.Context(), c) })
}

func (m *Module) handleYuandanInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.yuandanInfo(r.Context(), c) })
}

func (m *Module) handleYuandanClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.yuandanClaim(r.Context(), c) })
}

func (m *Module) handleSpringInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.springInfo(r.Context(), c) })
}

func (m *Module) handleSpringClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.springClaim(r.Context(), c) })
}

func (m *Module) handleLotteryList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.lotteryList(r.Context(), c) })
}

func (m *Module) handleLotteryDraw(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.lotteryDraw(r.Context(), c) })
}

func (m *Module) handleYuanbaoList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.yuanbaoList(r.Context(), c) })
}

func (m *Module) handleYuanbaoDraw(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.yuanbaoDraw(r.Context(), c) })
}

func (m *Module) handleMingtieExchange(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.mingtieExchange(r.Context(), c) })
}

func (m *Module) handleDIYGoods(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.diyGoods(r.Context(), c) })
}

func (m *Module) handleDIYInfos(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.diyInfos(r.Context(), c) })
}

func (m *Module) handleDIYBuy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.diyBuy(r.Context(), c) })
}

func (m *Module) handleVoucher(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.voucher(r.Context(), c) })
}

// handleVoucherLegacy 复现 VoucherController::checkVoucher (4399 老兑换码)。
// 本服没有 tbl_voucher_list, 兑换账与 get_voucher_prize_2 共用 _festivalState.voucher。
func (m *Module) handleVoucherLegacy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.voucher(r.Context(), c) })
}

// handleCleanVoucher / handleCleanVoucher2 复现 routes.php 的测试块守卫:
// 生产环境只有 uuid 含 "fzjhtest" 的请求可达, 其余按未注册路由返回 404。
func (m *Module) handleCleanVoucher(w http.ResponseWriter, r *http.Request) {
	m.cleanVoucher(w, r)
}

func (m *Module) handleCleanVoucher2(w http.ResponseWriter, r *http.Request) {
	m.cleanVoucher(w, r)
}

// cleanVoucher 是两个清理路由的共同实现: 生产环境只放行测试账号。
func (m *Module) cleanVoucher(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.cleanVoucherRecord(r.Context(), c)
	})
}

func (m *Module) handleSpendList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.spendList(r.Context(), c) })
}

func (m *Module) handleSpendClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.spendClaim(r.Context(), c) })
}

func (m *Module) handleSpendBuy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.spendBuy(r.Context(), c) })
}

func (m *Module) handleTotalSpendDetail(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.totalSpendDetail(r.Context(), c) })
}

func (m *Module) handleTotalSpendClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.totalSpendClaim(r.Context(), c) })
}

func (m *Module) handlePlanList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.planList(r.Context(), c) })
}

func (m *Module) handlePlanClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.planClaim(r.Context(), c) })
}

func (m *Module) handleYBConsumeInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.ybConsumeInfo(r.Context(), c) })
}

func (m *Module) handleYBConsumeClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.ybConsumeClaim(r.Context(), c) })
}

func (m *Module) handleZhaocaiInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.zhaocaiInfo(r.Context(), c) })
}

func (m *Module) handleZhaocaiClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.zhaocaiClaim(r.Context(), c) })
}

func (m *Module) handleWakingInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.wakingInfo(r.Context(), c) })
}

func (m *Module) handleWakingClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.wakingClaim(r.Context(), c) })
}

func (m *Module) handleWakingUnlock(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.wakingUnlock(r.Context(), c) })
}

func (m *Module) handlePracticeList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.practiceList(r.Context(), c) })
}

func (m *Module) handlePracticeClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.practiceClaim(r.Context(), c) })
}

func (m *Module) handlePracticeUnlock(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.practiceUnlock(r.Context(), c) })
}

func (m *Module) handleWumenInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.wumenInfo(r.Context(), c) })
}

func (m *Module) handleWumenClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.wumenClaim(r.Context(), c) })
}

func (m *Module) handleSmithyInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.smithyInfo(r.Context(), c) })
}

func (m *Module) handleSmithyClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.smithyClaim(r.Context(), c) })
}

func (m *Module) handleLuckyGoods(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.luckyGoods(r.Context(), c) })
}

func (m *Module) handleLuckyBuy(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.luckyBuy(r.Context(), c) })
}

func (m *Module) handleLuckyExchange(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.luckyExchange(r.Context(), c) })
}

func (m *Module) handleAnnivLoginList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.annivLoginList(r.Context(), c) })
}

func (m *Module) handleAnnivLoginClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.annivLoginClaim(r.Context(), c) })
}

func (m *Module) handleAnnivRewardList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.annivRewardList(r.Context(), c) })
}

func (m *Module) handleAnnivRewardClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.annivRewardClaim(r.Context(), c) })
}

func (m *Module) handleQixiInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.qixiInfo(r.Context(), c) })
}

func (m *Module) handleQixiTake(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.qixiTake(r.Context(), c) })
}

func (m *Module) handleQixiFinish(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.qixiFinish(r.Context(), c) })
}

func (m *Module) handleQixiBoard(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.qixiBoard(r.Context(), c) })
}

func (m *Module) handleQixiReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.qixiReward(r.Context(), c) })
}

func (m *Module) handleAllTypePoint(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.allTypePoint(r.Context(), c) })
}

func (m *Module) handlePersonalBoat(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.personalBoat(r.Context(), c) })
}

func (m *Module) handleBoatBoard(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.boatBoard(r.Context(), c) })
}

func (m *Module) handleBoatReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.boatReward(r.Context(), c) })
}

func (m *Module) handleDuanwuNotice(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.duanwuNotice(r.Context(), c) })
}

func (m *Module) handleExpelNian(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.expelNian(r.Context(), c) })
}

func (m *Module) handleExpelReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.expelReward(r.Context(), c) })
}

func (m *Module) handleEggInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.eggInfo(r.Context(), c) })
}

func (m *Module) handleEggAdd(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.eggAdd(r.Context(), c) })
}

func (m *Module) handleCalendar(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.calendar(r.Context(), c) })
}

func (m *Module) handleGameActivity(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.gameActivity(r.Context(), c) })
}

func (m *Module) handleXianshiPoints(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.xianshiPoints(r.Context(), c) })
}

func (m *Module) handleNewDailyList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.newDailyList(r.Context(), c) })
}

func (m *Module) handleNewDailyClaim(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.newDailyClaim(r.Context(), c) })
}

func (m *Module) handleShareLink(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.shareLink(r.Context(), c) })
}

func (m *Module) handleShare(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.share(r.Context(), c) })
}

func (m *Module) handleYuekaTimes(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.yuekaTimes(r.Context(), c) })
}

func (m *Module) handleYuekaGive(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.yuekaGive(r.Context(), c) })
}

func (m *Module) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.userInfo(r.Context(), c) })
}

func (m *Module) handleSaveUserInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.saveUserInfo(r.Context(), c) })
}

func (m *Module) handleUserUploadInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.userUploadInfo(r.Context(), c) })
}

func (m *Module) handleShopInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.shopInfo(r.Context(), c) })
}

func (m *Module) handleAnswerStatus(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.answerStatus(r.Context(), c) })
}

func (m *Module) handleAnswerSet(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.answerSet(r.Context(), c) })
}
