package agent

// Отдельный файл: в файле с //export преамбула не может содержать определения.

import "C"

//export v2pReopen
func v2pReopen() {
	if reopen != nil {
		reopen()
	}
}
