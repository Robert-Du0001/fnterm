package credential

// 这个包只做一件事：在进程内存里保存"记住的密码"的密文。
//
// 三条关键设计：
//  1. 密钥由 New() 在进程启动时随机生成，只存在于内存，重启即失效；
//  2. 加密用 AES-256-GCM，每次 Store 都生成新的随机 nonce；
//  3. 账号 uid 作为 AAD 参与认证，密文挪到别的 uid 名下就解不开。

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"sync"

	"fnterm/internal/buildinfo"
)

// Cache 是并发安全的 "uid -> 密码密文" 映射。
//
// 零值不可用，必须通过 New() 创建（aead 需要先初始化）。
type Cache struct {
	// disabled 为 true 时缓存整体关闭（商店版构建），
	// 所有方法都变成空操作，不会在内存里留下任何密码。
	disabled bool

	mu    sync.RWMutex // 保护 items；典型读多写少，所以用读写锁
	aead  cipher.AEAD  // AES-GCM 实例，创建后只读，可被多个 goroutine 同时使用
	items map[string]entry
	refs  map[string]int  // 当前有多少条连接在用这个账号
	keep  map[string]bool // 是否勾选了"记住密码"
}

// entry 是单个账号的密文条目。
//
// nonce 必须和密文一起保存：解密时要拿同一个 nonce 参与计算。
type entry struct {
	nonce  []byte
	cipher []byte // Seal 的输出：密文 + 16 字节认证标签
}

// New 生成一个进程级随机的 AES-256 密钥，并据此创建 GCM 实例。
//
// 密钥不落盘、不进环境变量、不写日志。进程重启后密钥变化，
// 之前保存的密文全部解不开，等价于"重启即忘记密码"。
func New() (*Cache, error) {
	// 商店版构建：整体关闭，连密钥都不生成，后续所有方法都是空操作。
	if !buildinfo.RememberPassword() {
		return &Cache{disabled: true}, nil
	}

	// make 只是分配一块 32 字节的零值切片，真正的随机填充在下一行。
	// 选 32 字节是因为 AES-256 要求密钥长度固定为 32 字节。
	key := make([]byte, 32)

	// crypto/rand 是密码学安全的随机源。
	// 这里出错说明系统熵源异常，必须直接中断，不能退回 time.Now() 之类的伪随机。
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("生成密钥失败: %w", err)
	}

	// 把裸密钥包装成 AES 分组密码（此时只完成了算法初始化，还不能直接加密）。
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("初始化 AES 失败: %w", err)
	}

	// GCM 是 AES 的"认证加密"模式：加密的同时产出认证标签。
	// 好处是解密时如果密文被改动，Open 会直接报错，而不是返回一段被篡改的数据。
	// 标准参数：nonce 12 字节，认证标签 16 字节。
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("初始化 GCM 失败: %w", err)
	}

	return &Cache{
		aead:  aead,
		items: make(map[string]entry),
		refs:  make(map[string]int),
		keep:  make(map[string]bool),
	}, nil
}

// Store 保存某个账号的密码（加密后）。
// uid 同时作为 AAD，防止把 A 的密文挪到 B 名下还能解开。
func (c *Cache) Store(uid string, password []byte) error {
	// 商店版：不缓存密码，直接忽略。
	if c.disabled {
		return nil
	}

	// 没有 uid 就无法建立索引；空密码没有保存价值。
	if uid == "" {
		return fmt.Errorf("uid 为空")
	}

	if len(password) == 0 {
		return fmt.Errorf("密码为空")
	}

	// 每次加密都必须用全新的随机 nonce。
	// 同一个密钥下重复使用 nonce 会让 GCM 的保密性和完整性同时崩掉，
	// 这是整个加密流程里最不能妥协的一条。
	// NonceSize() 在 GCM 下是 12，不写死数字是为了跟着实现走。
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("生成 nonce 失败: %w", err)
	}

	// Seal(dst, nonce, plaintext, additionalData)：
	//   - dst = nil：由 Seal 自己分配返回切片，不覆盖入参 password；
	//   - additionalData = uid：只参与完整性校验，不会写进密文；
	// 返回值是"密文 + 认证标签"。
	sealed := c.aead.Seal(nil, nonce, password, []byte(uid))

	// 写 map 必须加写锁（RWMutex 的 Lock）。
	// 同一 uid 再次 Store 会直接覆盖，相当于"密码改了，旧缓存作废"。
	c.mu.Lock()
	c.items[uid] = entry{nonce: nonce, cipher: sealed}
	c.mu.Unlock()

	return nil
}

// Load 取出明文密码。返回的切片由调用方用完后 clear()。
func (c *Cache) Load(uid string) ([]byte, bool) {
	if c.disabled {
		return nil, false
	}

	// 只在锁内把 entry 的两个切片引用拿出来，解密放到锁外做。
	// 这样耗时的 GCM 计算不会阻塞其它 goroutine 的读写。
	c.mu.RLock()
	e, ok := c.items[uid]
	c.mu.RUnlock()

	if !ok {
		return nil, false
	}

	// Open 解密前会先校验认证标签和 AAD：
	//   - 密文被篡改   -> 失败
	//   - uid 与写入时不一致 -> 失败（AAD 不匹配）
	// 失败一律当作"没有可用密码"，不向调用方暴露细节。
	plain, err := c.aead.Open(nil, e.nonce, e.cipher, []byte(uid))
	if err != nil {
		return nil, false
	}

	// 返回的是新分配的切片，调用方用完请 clear()。
	return plain, true
}

// Has 只判断是否存在，不做解密。
// 用于建立连接时先决定"要不要尝试自动登录"，避免白解密一次。
func (c *Cache) Has(uid string) bool {
	if c.disabled {
		return false
	}

	c.mu.RLock()
	_, ok := c.items[uid]
	c.mu.RUnlock()

	return ok
}

// Delete 删除某个账号的密码。
// map 的 delete 对不存在的键是安全的，所以重复调用没问题。
func (c *Cache) Delete(uid string) {
	if c.disabled {
		return
	}

	c.mu.Lock()
	delete(c.items, uid)
	delete(c.refs, uid)
	delete(c.keep, uid)
	c.mu.Unlock()
}

// SetKeep 记录"是否记住密码"。只影响最后一个连接断开后是否保留缓存。
func (c *Cache) SetKeep(uid string, keep bool) {
	if c.disabled {
		return
	}

	c.mu.Lock()
	c.keep[uid] = keep
	c.mu.Unlock()
}

// Acquire 在一条连接登录成功后调用：这个账号多了一个使用者。
func (c *Cache) Acquire(uid string) {
	if c.disabled {
		return
	}

	c.mu.Lock()
	c.refs[uid]++
	c.mu.Unlock()
}

// RefCount 返回当前有多少条连接在用这个账号。
func (c *Cache) RefCount(uid string) int {
	if c.disabled {
		return 0
	}

	c.mu.RLock()
	n := c.refs[uid]
	c.mu.RUnlock()

	return n
}

// Release 在连接结束时调用。所有连接都断开且没勾选"记住"时删除缓存。
func (c *Cache) Release(uid string) bool {
	if c.disabled {
		return false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.refs[uid] > 0 {
		c.refs[uid]--
	}

	if c.refs[uid] > 0 || c.keep[uid] {
		return false
	}

	delete(c.items, uid)
	delete(c.refs, uid)
	delete(c.keep, uid)

	return true
}
