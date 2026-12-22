package contentfill

import "net/http"

// handleTeacherShop 实现 POST /api/v5/get_teacher_shop。
func (m *Module) handleTeacherShop(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherShop(r.Context(), c.account, c.userID, c.teacherShopRequest())
	})
}

// handleBuyTeacherGood 实现 POST /api/v5/buy_teacher_good。
func (m *Module) handleBuyTeacherGood(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.BuyTeacherGood(r.Context(), c.account, c.userID, c.buyTeacherRequest())
	})
}

// handleAddZhipaiRecord 实现 POST /api/v5/add_zhipai_task_record。
func (m *Module) handleAddZhipaiRecord(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.AddZhipaiRecord(r.Context(), c.account, c.userID, c.zhipaiRequest())
	})
}

// handleZhipaiRecords 实现 GET /api/v5/get_zhipai_task_record。
func (m *Module) handleZhipaiRecords(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.ZhipaiRecords(r.Context(), c.account, c.userID)
	})
}

// handleActivityList 实现 POST /api/v5/get_activity_list。
func (m *Module) handleActivityList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.ActivityList(r.Context(), c.account, c.userID, c.activityListRequest())
	})
}

// handleFestivalMapInfo 实现 POST /api/v5/get_festivalmap_info。
func (m *Module) handleFestivalMapInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.FestivalMapInfo(r.Context(), c.account, c.userID, c.festivalMapRequest())
	})
}

// handleFirstGiftInfo 实现 GET /api/v5/get_first_festival_gift。
func (m *Module) handleFirstGiftInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.FirstGiftInfo(r.Context(), c.account, c.userID)
	})
}

// handleFirstGiftReceive 实现 POST /api/v5/receive_first_festival_gift。
func (m *Module) handleFirstGiftReceive(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.ReceiveFirstGift(r.Context(), c.account, c.userID, c.receiveFirstRequest())
	})
}

// handleMultiGiftList 实现 GET /api/v5/get_multi_festival_gift_list。
func (m *Module) handleMultiGiftList(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.MultiGiftList(r.Context(), c.account, c.userID)
	})
}

// handleMultiGiftReceive 实现 POST /api/v5/receive_multi_festival_gift。
func (m *Module) handleMultiGiftReceive(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.ReceiveMultiGift(r.Context(), c.account, c.userID, c.receiveMultiRequest())
	})
}

// handleInitTestFestival 实现 POST /api/v5/init_test_festival_data。
func (m *Module) handleInitTestFestival(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.InitTestFestivalData(r.Context(), c.account, c.userID, c.festivalTestRequest())
	})
}

// handleCleanTestFestival 实现 POST /api/v5/clean_test_festival_data。
func (m *Module) handleCleanTestFestival(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.CleanTestFestivalData(r.Context(), c.account, c.userID)
	})
}

// handleTeacherBuildItems 实现 POST /api/v5/get_teacherBuild_items。
func (m *Module) handleTeacherBuildItems(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherBuildItems(r.Context(), c.account, c.userID, c.teacherBuildRequest())
	})
}

// handleTeacherFeatInfo 实现 POST /api/v5/get_teacherFeat_info。
func (m *Module) handleTeacherFeatInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherFeatInfo(r.Context(), c.account, c.userID, c.featInfoRequest())
	})
}

// handleTeacherFeatReward 实现 POST /api/v5/get_teacherFeat_reward。
func (m *Module) handleTeacherFeatReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.TeacherFeatReward(r.Context(), c.account, c.userID, c.featRewardRequest())
	})
}

// handleSectRevitalizeInfo 实现 POST /api/v5/get_sectRevitalization_info。
func (m *Module) handleSectRevitalizeInfo(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.SectRevitalizationInfo(r.Context(), c.account, c.userID, c.sectInfoRequest())
	})
}

// handleSectRevitalizeReward 实现 POST /api/v5/get_sectRevitalization_reward。
func (m *Module) handleSectRevitalizeReward(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.SectRevitalizationReward(r.Context(), c.account, c.userID, c.sectRewardRequest())
	})
}

// handleFreshTask 实现 POST /api/v5/fresh_task_by_yuanbao。
func (m *Module) handleFreshTask(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.FreshTaskByYuanbao(r.Context(), c.account, c.userID, c.freshTaskRequest())
	})
}

// handleSpeedUpTeacherTask 实现 POST /api/v5/speed_up_teacher_task (私服扩展)。
func (m *Module) handleSpeedUpTeacherTask(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) {
		return m.service.SpeedUpTeacherTask(r.Context(), c.account, c.userID, c.speedUpRequest())
	})
}
