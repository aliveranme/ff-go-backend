// Package app 是组合根: 打开数据库、执行模块迁移并组装所有业务模块。
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules"
	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/activity"
	"aliveranme.io/ff-go-backend/internal/modules/advertise"
	"aliveranme.io/ff-go-backend/internal/modules/anniversary"
	"aliveranme.io/ff-go-backend/internal/modules/archive"
	"aliveranme.io/ff-go-backend/internal/modules/battle"
	"aliveranme.io/ff-go-backend/internal/modules/biwu"
	"aliveranme.io/ff-go-backend/internal/modules/challengemap"
	"aliveranme.io/ff-go-backend/internal/modules/channels"
	"aliveranme.io/ff-go-backend/internal/modules/common"
	"aliveranme.io/ff-go-backend/internal/modules/contentfill"
	"aliveranme.io/ff-go-backend/internal/modules/cron"
	"aliveranme.io/ff-go-backend/internal/modules/dailymisc"
	"aliveranme.io/ff-go-backend/internal/modules/diagnostics"
	"aliveranme.io/ff-go-backend/internal/modules/dreamworld"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/festival"
	"aliveranme.io/ff-go-backend/internal/modules/fight"
	"aliveranme.io/ff-go-backend/internal/modules/fist"
	"aliveranme.io/ff-go-backend/internal/modules/gameapi"
	"aliveranme.io/ff-go-backend/internal/modules/gm"
	"aliveranme.io/ff-go-backend/internal/modules/groupfight"
	"aliveranme.io/ff-go-backend/internal/modules/hanguptask"
	"aliveranme.io/ff-go-backend/internal/modules/homeland"
	"aliveranme.io/ff-go-backend/internal/modules/inheritskin"
	"aliveranme.io/ff-go-backend/internal/modules/intelligence"
	"aliveranme.io/ff-go-backend/internal/modules/lucky"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/mapshop"
	"aliveranme.io/ff-go-backend/internal/modules/meridian"
	"aliveranme.io/ff-go-backend/internal/modules/miscextra"
	"aliveranme.io/ff-go-backend/internal/modules/miscsystems"
	"aliveranme.io/ff-go-backend/internal/modules/notice"
	"aliveranme.io/ff-go-backend/internal/modules/payments"
	"aliveranme.io/ff-go-backend/internal/modules/players"
	"aliveranme.io/ff-go-backend/internal/modules/recycle"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/savetransfer"
	"aliveranme.io/ff-go-backend/internal/modules/selfskill"
	"aliveranme.io/ff-go-backend/internal/modules/shenbing"
	"aliveranme.io/ff-go-backend/internal/modules/shop"
	"aliveranme.io/ff-go-backend/internal/modules/social"
	"aliveranme.io/ff-go-backend/internal/modules/system"
	"aliveranme.io/ff-go-backend/internal/modules/tasksystem"
	"aliveranme.io/ff-go-backend/internal/modules/telemetry"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/modules/worldmap"
	"aliveranme.io/ff-go-backend/internal/modules/zhenpinge"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/auth"
	"aliveranme.io/ff-go-backend/internal/platform/config"
	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/observability"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
	"aliveranme.io/ff-go-backend/internal/platform/web"
)

// App 持有进程级资源与最终 HTTP handler。
type App struct {
	db               *sql.DB
	handler          http.Handler
	ledger           *wallet.Ledger
	roleData         *roledata.Service
	dataVer          *dataver.Counter
	officialPatterns map[string]struct{}
}

// New 打开 SQLite、执行所有模块的迁移并挂载路由。
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (_ *App, err error) {
	manifest, err := contentmeta.Load()
	if err != nil {
		return nil, fmt.Errorf("app: loading content manifest: %w", err)
	}
	if err = manifest.Verify(modules.ContentFS()); err != nil {
		return nil, fmt.Errorf("app: verifying embedded content: %w", err)
	}
	schema, err := contentmeta.LoadSchema()
	if err != nil {
		return nil, fmt.Errorf("app: loading content schema: %w", err)
	}
	if err = schema.Verify(modules.ContentFS()); err != nil {
		return nil, fmt.Errorf("app: validating embedded content schema: %w", err)
	}
	if err = contentmeta.VerifyTyped(manifest, modules.ContentFS()); err != nil {
		return nil, fmt.Errorf("app: verifying typed content: %w", err)
	}

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, closeDB(db))
		}
	}()

	if err = db.PingContext(ctx); err != nil {
		err = fmt.Errorf("app: pinging database: %w", err)
		return nil, err
	}

	var proto *protocol.Store
	if cfg.Protocol.Enabled {
		proto, err = protocol.New(protocol.Config{
			Key:            cfg.Protocol.BootstrapKey,
			IV:             cfg.Protocol.BootstrapIV,
			BootstrapMagic: cfg.Protocol.BootstrapMagic,
			ClientKey:      cfg.Protocol.ClientKey,
			SessionKey:     cfg.Protocol.SessionKey,
			PrivateUUID:    cfg.Protocol.PrivateUUID,
			BackendHost:    cfg.Protocol.BackendHost,
			SocketHost:     cfg.Protocol.SocketHost,
			UpdateHost:     cfg.Release.BaseURL,
			SessionKeyFile: cfg.Protocol.SessionKeyFile,
			ClientKeyFile:  cfg.Protocol.ClientKeyFile,
			TokenFile:      cfg.Protocol.TokenFile,
			UUIDFile:       cfg.Protocol.UUIDFile,
		})
		if err != nil {
			return nil, fmt.Errorf("app: initializing protocol: %w", err)
		}
	}

	walletMod := wallet.New(db)
	savesMod := saves.New(db, proto, log)
	roleData := roledata.New(savesMod.Store())
	savesMod.SetRoleLocker(roleData.Lock)
	dataVer := dataver.New(1)
	economyMod := economy.New(roleData, walletMod.Ledger(), proto, log)
	savesMod.SetYuanbaoProjector(economyMod.Service())
	const localInfoPath = "/local/info"
	accountOpts := []account.Option{
		account.WithServices(roleData, economyMod.Service(), dataVer),
		account.WithProduction(cfg.IsProduction()),
	}
	var archiveOpts []archive.Option
	var noticeOpts []notice.Option
	shopOpts := []shop.Option{shop.WithProduction(cfg.IsProduction())}
	localPayment := cfg.SinglePlayer && cfg.Payment.Mode != "off"
	if cfg.SinglePlayer {
		infoURL := strings.TrimRight(cfg.Protocol.BackendHost, "/") + localInfoPath
		accountOpts = append(accountOpts, account.WithLocalFeatures(infoURL))
		archiveOpts = append(archiveOpts, archive.WithLocalInfoURL(infoURL))
		noticeOpts = append(noticeOpts, notice.WithHistoryURL(infoURL))
		if localPayment {
			shopOpts = append(shopOpts, shop.WithLocalRechargeCatalog(miscextra.LocalRechargeCatalog()))
		}
	}
	accountMod := account.New(db, savesMod.Store(), walletMod.Ledger(), proto, log, accountOpts...)
	shopMod := shop.New(db, roleData, economyMod.Service(), walletMod.Ledger(), proto, log, shopOpts...)
	// 邮箱服务提前构造：fist / challengemap 的「背包满转邮件」需要构造注入。
	mailboxMod := mailbox.New(db, roleData, walletMod.Ledger(), proto, log)
	fistMod, err := fist.New(roleData, walletMod.Ledger(), proto, log,
		fist.WithDataVer(dataVer), fist.WithMailer(mailboxMod.Service()))
	if err != nil {
		return nil, fmt.Errorf("app: initializing fist: %w", err)
	}
	meridianMod := meridian.New(roleData, economyMod.Service(), dataVer, proto, log,
		meridian.WithPractice(fistMod.Service()))
	festivalMod := festival.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log)
	recycleMod := recycle.New(roleData, proto, dataVer, log)
	biwuMod, err := biwu.New(roleData, walletMod.Ledger(), dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing biwu: %w", err)
	}
	dreamWorldMod, err := dreamworld.New(roleData, economyMod.Service(), dataVer, proto, log, dreamworld.WithProduction(cfg.IsProduction()))
	if err != nil {
		return nil, fmt.Errorf("app: initializing dreamworld: %w", err)
	}
	challengeMapMod, err := challengemap.New(roleData, economyMod.Service(), dataVer, proto, log,
		challengemap.WithMailer(mailboxMod.Service()))
	if err != nil {
		return nil, fmt.Errorf("app: initializing challengemap: %w", err)
	}
	selfskillMod, err := selfskill.New(roleData, walletMod.Ledger(), dataVer, proto, log, selfskill.WithProduction(cfg.IsProduction()))
	if err != nil {
		return nil, fmt.Errorf("app: initializing selfskill: %w", err)
	}
	shenbingMod, err := shenbing.New(db, roleData, economyMod.Service(), dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing shenbing: %w", err)
	}
	zhenpingeMod, err := zhenpinge.New(roleData, dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing zhenpinge: %w", err)
	}
	taskSystemMod, err := tasksystem.New(roleData, economyMod.Service(), mailboxMod.Service(), proto, dataVer, log, tasksystem.WithPeerDirectory(tasksystem.NewRolePeerDirectory(db)))
	if err != nil {
		return nil, fmt.Errorf("app: initializing tasksystem: %w", err)
	}
	anniversaryMod := anniversary.New(roleData, mailboxMod.Service(), proto, log)
	miscMod := miscsystems.New(db, roleData, economyMod.Service(), walletMod.Ledger(), dataVer, mailboxMod.Service(), proto, log)
	contentfillMod := contentfill.New(db, roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log)
	inheritskinMod := inheritskin.New(db, roleData, walletMod.Ledger(), savesMod.Store(), mailboxMod.Service(), dataVer, proto, log)
	activityMod, err := activity.New(roleData, walletMod.Ledger(), mailboxMod.Service(), proto, dataVer, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing activity: %w", err)
	}

	archiveMod := archive.New(db, savesMod.Store(), roleData, proto, log, archiveOpts...)
	socialMod := social.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log, social.WithProduction(cfg.IsProduction()))
	homelandMod := homeland.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log,
		homeland.WithProduction(cfg.IsProduction()), homeland.WithLandDatabase(db))
	dailyMod := dailymisc.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log,
		dailymisc.WithProduction(cfg.IsProduction()),
		dailymisc.WithPropValidator(inheritskinMod.Service().HasProp))
	gmMod := gm.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log,
		gm.WithProduction(cfg.IsProduction()),
		gm.WithAllowAll(cfg.GM.Mode == "all"),
		gm.WithDisabled(cfg.GM.Mode == "off"),
		gm.WithThemeReset(inheritskinMod.Service().ResetUIThemes))
	worldMapMod := worldmap.New(roleData, dataVer, proto, log, worldmap.WithProduction(cfg.IsProduction()))
	luckyMod := lucky.New(roleData, economyMod.Service(), dataVer, proto, log, lucky.WithProduction(cfg.IsProduction()))
	commonMod, err := common.New(roleData, dataVer, walletMod.Ledger(), proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing common: %w", err)
	}
	intelligenceMod, err := intelligence.New(roleData, walletMod.Ledger(), dataVer, proto, log, intelligence.WithProduction(cfg.IsProduction()))
	if err != nil {
		return nil, fmt.Errorf("app: initializing intelligence: %w", err)
	}
	battleMod, err := battle.New(db, roleData, dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing battle: %w", err)
	}
	fightMod, err := fight.New(roleData, walletMod.Ledger(), dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing fight: %w", err)
	}
	hangUpMod, err := hanguptask.New(roleData, dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing hanguptask: %w", err)
	}
	groupFightMod, err := groupfight.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log,
		groupfight.WithSinglePlayer(cfg.SinglePlayer),
		groupfight.WithNotificationSink(func(ctx context.Context, n groupfight.Notification) error {
			return mailboxMod.Service().DeliverNotice(ctx, mailbox.Notice{
				AccountID: n.AccountID,
				UserID:    n.UserID,
				Key:       n.Key,
				Title:     n.Title,
				Text:      n.Text,
			})
		}))
	if err != nil {
		return nil, fmt.Errorf("app: initializing groupfight: %w", err)
	}
	mapShopMod := mapshop.New(roleData, economyMod.Service(), walletMod.Ledger(), dataVer, proto, log)
	miscExtraMod, err := miscextra.New(roleData, economyMod.Service(), dataVer, walletMod.Ledger(), proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing miscextra: %w", err)
	}
	// 充值短路：check_pay_sign、/local/recharge、首充/每日充值共用同一份本地账。
	if localPayment {
		accountMod.SetLocalRecharge(miscExtraMod.Service())
		festivalMod.Service().SetRechargeTotal(miscExtraMod.Service().RechargeTotal)
		festivalMod.Service().SetRechargeDaily(miscExtraMod.Service().RechargeDaily)
		activityMod.Service().SetRechargeTotal(miscExtraMod.Service().RechargeTotal)
		contentfillMod.Service().SetRechargeTotal(miscExtraMod.Service().RechargeTotal)
		commonMod.Service().SetRechargeTotal(miscExtraMod.Service().RechargeTotal)
		miscExtraMod.Service().SetPaidPageUnlock(festivalMod.Service().UnlockPaidProduct)
	}
	saveTransferMod, err := savetransfer.New(db, cfg.DataDir, dataVer, proto, log)
	if err != nil {
		return nil, fmt.Errorf("app: initializing savetransfer: %w", err)
	}
	paymentsMod := payments.New(db, log,
		payments.WithProduction(cfg.IsProduction()),
		payments.WithNoticeQueue(mailboxMod.Service()))
	accountMod.SetPaymentRecorder(paymentsMod)

	// 模块列表就是单体的全部业务边界, 新增模块在这里注册一次。
	modules := []module.Module{
		system.New(db, log),
		paymentsMod,
		players.New(db, log),
		walletMod,
		savesMod,
		accountMod,
		archiveMod,
		socialMod,
		homelandMod,
		diagnostics.New(log),
		dailyMod,
		gmMod,
		mapShopMod,
		groupFightMod,
		fightMod,
		battleMod,
		taskSystemMod,
		hangUpMod,
		intelligenceMod,
		luckyMod,
		channels.New(log),
		commonMod,
		worldMapMod,
		miscExtraMod,
		economyMod,
		shopMod,
		fistMod,
		meridianMod,
		festivalMod,
		activityMod,
		recycleMod,
		selfskillMod,
		challengeMapMod,
		dreamWorldMod,
		biwuMod,
		shenbingMod,
		zhenpingeMod,
		notice.New(proto, log, noticeOpts...),
		mailboxMod,
		advertise.New(db, log),
		anniversaryMod,
		miscMod,
		cron.New(log),
		contentfillMod,
		inheritskinMod,
		saveTransferMod,
		telemetry.New(proto, log),
	}
	if proto != nil {
		modules = append(modules, gameapi.New(proto, log,
			gameapi.WithProduction(cfg.IsProduction()),
			gameapi.WithSinglePlayer(cfg.SinglePlayer),
			gameapi.WithRelease(cfg.Release.Dir, cfg.Release.BaseURL),
			gameapi.WithReleasePublicKey(cfg.Release.PublicKey),
			gameapi.WithUpdateDefaults(cfg.Release.VersionCode, cfg.Release.VersionName, cfg.Release.Force)))
	}

	sources := make([]database.Source, 0, len(modules))
	for _, mod := range modules {
		if migrations := mod.Migrations(); migrations != nil {
			sources = append(sources, database.Source{Name: mod.Name(), FS: migrations})
		}
	}
	if err = database.Migrate(ctx, db, sources...); err != nil {
		err = fmt.Errorf("app: migrating database: %w", err)
		return nil, err
	}

	// 一次性回放旧版本购买：补齐限时特权到期时间、一次性礼包限购，以及
	// 旧观影堂 4 天订单的 10 天差额。各模块内部按订单/序列幂等。
	if rows, queryErr := db.QueryContext(ctx,
		`SELECT account_id, userid FROM account_roles WHERE userid > 0
		 UNION SELECT account_id, userid FROM role_saves WHERE userid > 0`); queryErr != nil {
		log.Warn("listing roles for legacy purchase backfill", "error", queryErr)
	} else {
		for rows.Next() {
			var accountID string
			var userID int64
			if scanErr := rows.Scan(&accountID, &userID); scanErr != nil {
				log.Warn("scanning role for legacy purchase backfill", "error", scanErr)
				continue
			}
			if err := shopMod.Service().BackfillLegacyPurchases(ctx, accountID, userID); err != nil {
				log.Warn("backfilling legacy shop purchases", "account", accountID, "user", userID, "error", err)
			}
			if err := miscExtraMod.Service().CompensateLegacyViewing(ctx, accountID, userID); err != nil {
				log.Warn("compensating legacy viewing privilege", "account", accountID, "user", userID, "error", err)
			}
		}
		if err := rows.Close(); err != nil {
			log.Warn("closing legacy purchase backfill rows", "error", err)
		}
	}

	mux := http.NewServeMux()
	for _, mod := range modules {
		mod.Register(mux)
	}
	if localPayment {
		miscExtraMod.RegisterLocalRecharge(mux, account.NewStore(db).ActiveRole)
	}
	if cfg.SinglePlayer {
		saveTransferMod.RegisterLocalArchives(mux)
		mux.HandleFunc("GET "+localInfoPath, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if _, err := w.Write([]byte("本地单机服务\n\n游戏进度、角色和虚拟充值保存在设备上的 SQLite。\n使用 Android 启动器中的本地存档入口可导入或导出备份。")); err != nil {
				log.Debug("writing local service information", "error", err)
			}
		})
	}

	authStore := auth.NewStore(db)
	if err := authStore.Migrate(ctx); err != nil {
		return nil, fmt.Errorf("app: migrating auth store: %w", err)
	}
	accountStore := account.NewStore(db)
	authMW := auth.New(auth.Config{
		Mode:       cfg.Auth.Mode,
		HeaderName: cfg.Auth.HeaderName,
		AdminToken: cfg.Auth.AdminToken,
		Store:      authStore,
		Log:        log,
		Validator: func(ctx context.Context, accountID string, userID int64) bool {
			owner, err := accountStore.RoleAccount(ctx, userID)
			return err == nil && owner == accountID
		},
		ActiveUser: accountStore.ActiveRole,
	})
	if cfg.Auth.Mode == "token" {
		mux.Handle("/admin/auth/", authMW.AdminHandler())
	}

	skip := make(map[string]struct{})
	for _, mod := range modules {
		if provider, ok := mod.(interface{ OfficialPatterns() []string }); ok {
			for _, pattern := range provider.OfficialPatterns() {
				skip[pattern] = struct{}{}
			}
		}
	}
	officialapi.InstallAll(mux, skip, proto, log)

	recorder := observability.New(log, cfg.Observability.SlowRequestThreshold)
	if cfg.Observability.MetricsEnabled {
		mux.Handle("GET /metrics", recorder.Metrics())
	}

	patterns := make(map[string]struct{}, len(skip))
	for pattern := range skip {
		patterns[pattern] = struct{}{}
	}
	return &App{
		db:               db,
		handler:          recorder.Wrap(web.NewHandler(log, authMW.Wrap(mux))),
		ledger:           walletMod.Ledger(),
		roleData:         roleData,
		dataVer:          dataVer,
		officialPatterns: patterns,
	}, nil
}

// Handler 返回挂好中间件的 HTTP handler。
func (a *App) Handler() http.Handler { return a.handler }

// Wallet 返回钱包账本（供后续商店/活动模块注入）。
func (a *App) Wallet() *wallet.Ledger { return a.ledger }

// RoleData 返回角色档服务（供后续经济/活动/家园模块注入）。
func (a *App) RoleData() *roledata.Service { return a.roleData }

// DataVer 返回行为版本计数器。
func (a *App) DataVer() *dataver.Counter { return a.dataVer }

// OfficialCoverage 报告官方路由中有多少条已由业务模块接管。
// 一条路由的所有展开 pattern 都存在才算实现，与 officialapi.Registry 判定一致。
func (a *App) OfficialCoverage() (implemented, total int) {
	if a == nil {
		return 0, len(officialapi.Routes)
	}
	for _, route := range officialapi.Routes {
		ok := len(route.Patterns) > 0
		for _, pattern := range route.Patterns {
			if _, exists := a.officialPatterns[officialapi.Key(route.Method, pattern)]; !exists {
				ok = false
				break
			}
		}
		if ok {
			implemented++
		}
	}
	return implemented, len(officialapi.Routes)
}

// MissingOfficialRoutes 返回仍未接管的官方 method+pattern。
func (a *App) MissingOfficialRoutes() []string {
	if a == nil {
		return nil
	}
	var missing []string
	for _, route := range officialapi.Routes {
		for _, pattern := range route.Patterns {
			key := officialapi.Key(route.Method, pattern)
			if _, exists := a.officialPatterns[key]; !exists {
				missing = append(missing, key)
			}
		}
	}
	return missing
}

// Close 释放数据库连接。
func (a *App) Close() error { return closeDB(a.db) }

func closeDB(db *sql.DB) error {
	if err := db.Close(); err != nil {
		return fmt.Errorf("app: closing database: %w", err)
	}
	return nil
}
