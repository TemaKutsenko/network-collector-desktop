package excel

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"network-collector/internal/devices"
)

var headers = []string{
	"Название", "IP-адрес", "Производитель", "Модель", "Описание",
	"Город", "Организация", "Корпус", "Этаж", "Помещение",
	"Syslog", "Backup", "Протокол backup",
}

// aliases: нормализованный заголовок столбца -> поле.
var aliases = map[string]string{
	"название": "name", "name": "name", "device": "name", "устройство": "name",
	"ip": "ip", "ip-адрес": "ip", "ip адрес": "ip", "ip_address": "ip", "ipадрес": "ip",
	"производитель": "manufacturer", "manufacturer": "manufacturer", "вендор": "manufacturer",
	"модель": "model", "model": "model",
	"описание": "description", "description": "description",
	"город": "city", "city": "city",
	"организация": "organization", "organization": "organization",
	"корпус": "building", "building": "building",
	"этаж": "floor", "floor": "floor",
	"помещение": "room", "room": "room", "кабинет": "room",
	"syslog": "syslog",
	"backup": "backup", "бэкап": "backup",
	"протокол backup": "protocol", "протокол": "protocol", "backup_protocol": "protocol",
}

func Export(list []devices.Device) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "Устройства"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	head := make([]interface{}, len(headers))
	for i, h := range headers {
		head[i] = h
	}
	if err := f.SetSheetRow(sheet, "A1", &head); err != nil {
		return nil, err
	}
	for i, d := range list {
		row := []interface{}{
			d.Name, d.IPAddress, d.Manufacturer, d.Model, d.Description,
			d.City, d.Organization, d.Building, d.Floor, d.Room,
			yesNo(d.SyslogEnabled), yesNo(d.BackupEnabled), d.BackupProtocol,
		}
		if err := f.SetSheetRow(sheet, "A"+strconv.Itoa(i+2), &row); err != nil {
			return nil, err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func yesNo(b bool) string {
	if b {
		return "да"
	}
	return "нет"
}

func parseBool(s string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return def
	case "1", "да", "yes", "y", "true", "+", "x", "●", "вкл":
		return true
	}
	return false
}

func normHeader(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// Import читает первый лист. Обязателен столбец с IP-адресом.
// Если столбцов Syslog/Backup нет, Syslog включается, Backup — нет.
func Import(r io.Reader) ([]devices.Device, []string, error) {
	f, err := excelize.OpenReader(r)
	if err != nil {
		return nil, nil, fmt.Errorf("не удалось прочитать Excel-файл: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, errors.New("в файле нет листов")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, nil, err
	}
	if len(rows) < 2 {
		return nil, nil, errors.New("в файле нет данных")
	}

	col := map[string]int{}
	for i, h := range rows[0] {
		if field, ok := aliases[normHeader(h)]; ok {
			if _, dup := col[field]; !dup {
				col[field] = i
			}
		}
	}
	if _, ok := col["ip"]; !ok {
		return nil, nil, errors.New("не найден столбец с IP-адресом (IP, IP-адрес)")
	}

	var list []devices.Device
	for _, row := range rows[1:] {
		get := func(field string) string {
			i, ok := col[field]
			if !ok || i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		ip := get("ip")
		if ip == "" {
			continue
		}
		name := get("name")
		if name == "" {
			name = ip
		}
		list = append(list, devices.Device{
			Name:           name,
			IPAddress:      ip,
			Manufacturer:   get("manufacturer"),
			Model:          get("model"),
			Description:    get("description"),
			City:           get("city"),
			Organization:   get("organization"),
			Building:       get("building"),
			Floor:          get("floor"),
			Room:           get("room"),
			SyslogEnabled:  parseBool(get("syslog"), true),
			BackupEnabled:  parseBool(get("backup"), false),
			BackupProtocol: get("protocol"),
		})
	}
	return list, nil, nil
}
