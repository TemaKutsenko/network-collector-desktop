import { useEffect, useState } from 'react'
import { callGo } from '../App'

type Stats = {
  total: number
  syslog_on: number
  backup_on: number
}

export default function DashboardPage() {
  const [stats, setStats] = useState<Stats>({ total: 0, syslog_on: 0, backup_on: 0 })
  const [collector, setCollector] = useState({ running: false })
  const [loading, setLoading] = useState(true)

  const refresh = async () => {
    try {
      const [s, c] = await Promise.all([
        callGo<Stats>('GetDeviceStats'),
        callGo<{ running: boolean }>('GetCollectorStatus'),
      ])
      if (s) {
        setStats({
          total: s.total ?? 0,
          syslog_on: s.syslog_on ?? 0,
          backup_on: s.backup_on ?? 0,
        })
      }
      if (c) setCollector(c)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    refresh()
  }, [])

  const toggleCollector = async () => {
    if (collector.running) {
      await callGo('StopCollector')
    } else {
      await callGo('StartCollector')
    }
    refresh()
  }

  if (loading) {
    return <div className="text-muted">Загрузка…</div>
  }

  return (
    <div>
      <div className="page-title">Обзор</div>
      <div className="page-subtitle">Состояние системы сбора и учёта</div>

      <div className="stats-row">
        <div className="stat-card">
          <div className="label">Устройств</div>
          <div className="value">{stats.total}</div>
        </div>
        <div className="stat-card">
          <div className="label">Syslog включён</div>
          <div className="value">{stats.syslog_on}</div>
        </div>
        <div className="stat-card">
          <div className="label">Backup включён</div>
          <div className="value">{stats.backup_on}</div>
        </div>
      </div>

      <div className="card">
        <div className="flex items-center gap-3" style={{ justifyContent: 'space-between' }}>
          <div>
            <div style={{ fontWeight: 500, marginBottom: 4 }}>Служба сбора</div>
            <div className="text-muted" style={{ fontSize: 13 }}>
              Syslog · TFTP · FTP · SFTP · SCP
            </div>
          </div>
          <div className="flex items-center gap-3">
            <span className={`badge ${collector.running ? 'badge-ok' : 'badge-off'}`}>
              <span className="dot" />
              {collector.running ? 'Работает' : 'Остановлена'}
            </span>
            <button
              className={collector.running ? 'btn-secondary' : 'btn-primary'}
              onClick={toggleCollector}
            >
              {collector.running ? 'Остановить' : 'Запустить'}
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
