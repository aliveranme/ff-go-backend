package mailbox

import "errors"

var (
	// ErrMailNotFound 表示邮件不在邮驿里（官方 errcode 2）。
	ErrMailNotFound = errors.New("mailbox: mail not found")
	// ErrMailExpired 表示邮件已过期（官方 errcode 2）。
	ErrMailExpired = errors.New("mailbox: mail expired")
	// ErrGrant 表示附件发放失败；邮件不会被标成已领取，可以重试。
	ErrGrant = errors.New("mailbox: granting attachments failed")
	// ErrStateMissing 表示邮箱账没有初始化（正常路径不会出现）。
	ErrStateMissing = errors.New("mailbox: mailbox state missing")
	// ErrInvalidRequest 表示请求体解不开（官方 errcode 1）。
	ErrInvalidRequest = errors.New("mailbox: invalid request")
)
