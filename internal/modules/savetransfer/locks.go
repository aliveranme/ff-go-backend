package savetransfer

import "sync"

// accountLocks 按账号串行化 export/import/list/delete。条目引用计数，
// 无等待者时移除，避免账号数量增长后泄漏 map。
type accountLocks struct {
	mu      sync.Mutex
	entries map[string]*accountLock
}

type accountLock struct {
	mu   sync.Mutex
	refs int
}

func (l *accountLocks) lock(key string) func() {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[string]*accountLock)
	}
	entry, ok := l.entries[key]
	if !ok {
		entry = &accountLock{}
		l.entries[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()

		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.entries, key)
		}
		l.mu.Unlock()
	}
}
