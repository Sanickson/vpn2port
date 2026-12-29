package l2tp

// Goodbye сообщает серверу о закрытии туннеля (StopCCN), чтобы он не держал старый сеанс.
// Отправка один раз, подтверждения не ждём.
func (t *Tunnel) Goodbye() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state == stateClosed {
		return
	}
	var b avpBuilder
	b.addUint16(avpMessageType, msgStopCCN)
	b.addUint16(avpAssignedTunnelID, t.localTunnelID)
	b.addUint16(1 /* Result Code */, 1)
	t.queueControl(0, b.bytes())
}
