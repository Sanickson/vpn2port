package l2tp

// vpn2port: перевыпуск ключей. Заранее проводится новое согласование IKE (фазы 1 и 2) на том же
// сокете; когда оно готово, исходящий трафик переходит на новые ключи, а туннель L2TP и PPP не
// трогаются, поэтому соединения внутри VPN не рвутся. Не удалось: работаем на прежних ключах и
// пробуем снова.

import (
	"time"

	"github.com/Sanickson/vpn2port/internal/ikev1"
)

const rekeyRetry = time.Minute

func (c *Client) newIKE(h ikev1.Handler) *ikev1.Session {
	return ikev1.NewSession(ikev1.Config{
		Role:      ikev1.Initiator,
		PSK:       c.cfg.PSK,
		LocalIP:   c.localIP,
		PeerIP:    c.cfg.ServerIP,
		LocalPort: c.localPort,
		PeerPort:  uint16(c.ikeAddr.Port),
		Send:      c.sendIKE,
		Handler:   h,
		Logger:    c.logger,
	})
}

// ikeInbound отдаёт пакет обоим обменам: чужие cookie каждый отбрасывает сам.
func (c *Client) ikeInbound(msg []byte) {
	c.mu.Lock()
	current, next := c.ike, c.next
	c.mu.Unlock()
	current.HandleInbound(msg)
	if next != nil {
		next.HandleInbound(msg)
	}
}

func (c *Client) rekeyLoop() {
	if c.cfg.Rekey <= 0 {
		return
	}
	timer := time.NewTimer(c.cfg.Rekey)
	defer timer.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-timer.C:
		}
		c.mu.Lock()
		ready := c.sa != nil
		c.mu.Unlock()
		if !ready {
			timer.Reset(c.cfg.Rekey)
			continue
		}
		result := make(chan bool, 1)
		h := &rekeyHandler{c: c, result: result}
		h.session = c.newIKE(h)
		c.mu.Lock()
		c.next = h.session
		c.mu.Unlock()
		c.logger.Printf("l2tp: rekeying")
		h.session.Start()
		select {
		case <-c.done:
			return
		case ok := <-result:
			if ok {
				timer.Reset(c.cfg.Rekey)
				continue
			}
		}
		timer.Reset(min(rekeyRetry, c.cfg.Rekey))
	}
}

// rekeyHandler принимает итог нового обмена. Вызывается из разбора пакета под замком самого
// обмена, поэтому здесь нельзя обращаться к нему же.
type rekeyHandler struct {
	c       *Client
	session *ikev1.Session
	result  chan bool
}

func (h *rekeyHandler) Established(r ikev1.Result) {
	c := h.c
	c.mu.Lock()
	old := c.ike
	c.prevSA, c.sa = c.sa, newESPSA(r)
	c.ike, c.next = h.session, nil
	c.mu.Unlock()
	c.logger.Printf("l2tp: rekeyed")
	go func() { _ = old.Delete() }()
	h.result <- true
}

func (h *rekeyHandler) Failed(err error) {
	c := h.c
	c.mu.Lock()
	c.next = nil
	c.mu.Unlock()
	c.logger.Printf("l2tp: rekey failed, keeping the old keys: %v", err)
	h.result <- false
}
