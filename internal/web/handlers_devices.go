package web

import (
	"fmt"
	"net/http"

	"network-collector/internal/devices"
	"network-collector/internal/excel"
)

type deviceResponse struct {
	devices.Device
	LinkedSyslog  int64 `json:"linked_syslog"`
	LinkedBackups int64 `json:"linked_backups"`
}

func (s *Server) handleDevicesList(w http.ResponseWriter, r *http.Request) {
	list, err := s.d.Devices.List()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUnknown(w http.ResponseWriter, r *http.Request) {
	list, err := s.unknownDevices()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleDeviceCreate(w http.ResponseWriter, r *http.Request) {
	var d devices.Device
	if !decodeBody(w, r, &d) {
		return
	}
	if err := s.d.Devices.Create(&d); err != nil {
		s.fail(w, err)
		return
	}
	res, err := s.d.Linker.LinkUnknown(&d)
	if err != nil {
		s.d.Events.Error("web", "привязка данных к устройству %s: %v", d.IPAddress, err)
	}
	writeJSON(w, http.StatusCreated, deviceResponse{d, res.Syslog, res.Backups})
}

func (s *Server) handleDeviceUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный id")
		return
	}
	var d devices.Device
	if !decodeBody(w, r, &d) {
		return
	}
	d.ID = id
	if err := s.d.Devices.Update(&d); err != nil {
		s.fail(w, err)
		return
	}
	res, err := s.d.Linker.LinkUnknown(&d)
	if err != nil {
		s.d.Events.Error("web", "привязка данных к устройству %s: %v", d.IPAddress, err)
	}
	writeJSON(w, http.StatusOK, deviceResponse{d, res.Syslog, res.Backups})
}

func (s *Server) handleDeviceDelete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный id")
		return
	}
	if err := s.d.Devices.Delete(id); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	list, err := s.d.Devices.List()
	if err != nil {
		s.fail(w, err)
		return
	}
	data, err := excel.Export(list)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	attachment(w, "devices.xlsx")
	_, _ = w.Write(data)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Не удалось получить файл: "+err.Error())
		return
	}
	defer file.Close()

	list, _, err := excel.Import(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, updated := 0, 0
	errs := []string{}
	for i := range list {
		d := list[i]
		existing, known, err := s.d.Devices.ResolveByIP(d.IPAddress)
		if err == nil && known {
			d.ID = existing.ID
			err = s.d.Devices.Update(&d)
			if err == nil {
				updated++
			}
		} else if err == nil {
			err = s.d.Devices.Create(&d)
			if err == nil {
				created++
			}
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", d.IPAddress, err))
			continue
		}
		if _, err := s.d.Linker.LinkUnknown(&d); err != nil {
			errs = append(errs, fmt.Sprintf("%s (привязка данных): %v", d.IPAddress, err))
		}
	}
	s.d.Events.Info("web", "импорт Excel: добавлено %d, обновлено %d, ошибок %d", created, updated, len(errs))
	writeJSON(w, http.StatusOK, map[string]any{"created": created, "updated": updated, "errors": errs})
}
