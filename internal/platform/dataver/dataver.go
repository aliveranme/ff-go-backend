// Package dataver 提供进程级单调递增的 dataVer。
//
// 客户端 ServerActionSystem:setDataVersion 要求 data.dataVer 是数字；
// 许多行为接口走 __saveAction(data.dataVer)。官方/私服按会话递增，本机单进程
// 用原子计数器即可，重启后从 1 重新开始不影响客户端判断“有变化”。
package dataver

import "sync/atomic"

// Counter 是并发安全的 dataVer 计数器。
type Counter struct {
	value atomic.Int64
}

// New 创建计数器，first Next() 返回 start+1。
func New(start int64) *Counter {
	c := &Counter{}
	c.value.Store(start)
	return c
}

// Next 返回下一个版本号。
func (c *Counter) Next() int64 { return c.value.Add(1) }
