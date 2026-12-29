package vpn

import (
	"errors"
	"net"
	"time"
)

var (
	errSlept   = errors.New("компьютер спал")
	errNetwork = errors.New("сеть изменилась")
)

const (
	watchEvery = 5 * time.Second
	sleepGap   = 30 * time.Second
	// persistDelay это пауза между повторами, когда быстрые попытки кончились, а сдаваться нельзя
	persistDelay = time.Minute
)

// localAddr это адрес, с которого сейчас идут пакеты к серверу. Соединение UDP только смотрит
// таблицу маршрутов, пакетов не шлёт.
func localAddr(raddr *net.UDPAddr) (net.IP, error) {
	probe, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return nil, err
	}
	defer probe.Close()
	return probe.LocalAddr().(*net.UDPAddr).IP, nil
}

// changed сообщает, почему прежнее соединение уже не годится: между проверками прошло слишком
// много настоящего времени (сон) или пакеты к серверу пошли бы с другого адреса.
func changed(last, now time.Time, was, is net.IP, routeErr error) error {
	// Round(0) убирает монотонное время: на macOS оно во сне стоит
	if now.Round(0).Sub(last.Round(0)) > sleepGap {
		return errSlept
	}
	if routeErr != nil || !was.Equal(is) {
		return errNetwork
	}
	return nil
}

// retryDelay это пауза перед следующей попыткой; false: пора сдаться. persist: подключение уже
// работало, и программа должна восстановить его, когда бы сеть ни вернулась.
func retryDelay(failed int, persist bool) (time.Duration, bool) {
	if failed < len(delays) {
		return delays[failed], true
	}
	if persist {
		return persistDelay, true
	}
	return 0, false
}
