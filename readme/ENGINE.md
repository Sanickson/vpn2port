# Режим движка

Для другой программы: `vpn2port engine`, по процессу на VPN. На диск ничего не пишется. На macOS
программа лежит в `/Applications/vpn2port.app/Contents/MacOS/vpn2port`.

В stdin одна строка JSON:

    {"server":"…","user":"…","password":"…","psk":"…","socks":"127.0.0.1:0","forwards":["3050:db:3050"],"rekey":2700}

`socks`, `forwards`, `rekey` (секунды, 0 выключает) можно не задавать. Закрытие stdin отключает VPN.

В stdout по строке JSON на событие, поле `event`:

| Событие | Поля |
|---|---|
| `listening` | `socks`: адрес SOCKS5 |
| `connecting` | |
| `connected` | `address`, `dns` |
| `lost` | `error`, `retry` (секунды до повтора) |
| `failed` | `error`, `auth` (неверный пароль или ключ); процесс завершается с кодом 1 |
| `stopped` | отключено по просьбе |

Журнал идёт в stderr.
