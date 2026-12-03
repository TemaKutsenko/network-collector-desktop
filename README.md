# Network Collector (Desktop)

Система управления сетевой инфраструктурой. Desktop-приложение на Wails + существующее ядро сбора Syslog и резервных копий.

## Стиль интерфейса

Японский минимализм: спокойная палитра, много воздуха, чистая типографика, минимум декора.

## Структура

```
cmd/          — (legacy)
app/          — Wails App (мост к frontend)
frontend/     — React + TypeScript UI
internal/     — бизнес-логика (из предыдущей версии)
main.go       — точка входа Wails
wails.json    — конфигурация Wails
config.yaml   — настройки
```

## Требования

- Go 1.22+
- Node.js 18+
- Wails CLI v2 (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)

## Разработка

```bash
# 1. Установить зависимости frontend
cd frontend
npm install
cd ..

# 2. Запуск в режиме разработки
wails dev

# 3. Сборка
wails build
```

## Этап 1 (текущий)

- Каркас Wails-приложения
- Реестр устройств (список, создание, редактирование, удаление)
- Поиск по устройствам
- Статистика и статус коллектора (заглушка запуска)
- Дизайн в стиле японского минимализма

Следующие этапы: Syslog viewer, Backups, Monitoring, IPAM, Diagnostics, Option 82.
