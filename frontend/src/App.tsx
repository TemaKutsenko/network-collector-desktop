import { useState, useEffect } from 'react'
import DevicesPage from './pages/DevicesPage'
import DashboardPage from './pages/DashboardPage'

type Page = 'dashboard' | 'devices' | 'syslog' | 'backups' | 'settings'

declare global {
  interface Window {
    go?: {
      app?: {
        App?: {
          GetAppInfo: () => Promise<Record<string, string>>
          ListDevices: () => Promise<any[]>
          GetDevice: (id: number) => Promise<any>
          CreateDevice: (d: any) => Promise<any>
          UpdateDevice: (d: any) => Promise<void>
          DeleteDevice: (id: number) => Promise<void>
          GetDeviceStats: () => Promise<Record<string, number>>
          GetCollectorStatus: () => Promise<{ running: boolean }>
          StartCollector: () => Promise<void>
          StopCollector: () => Promise<void>
        }
      }
    }
  }
}

// Helper to call Go methods safely (works both in Wails and in browser for UI development)
export async function callGo<T>(method: string, ...args: any[]): Promise<T> {
  const app = window.go?.app?.App
  if (app && typeof (app as any)[method] === 'function') {
    return (app as any)[method](...args)
  }
  // Fallback mock for pure frontend development
  console.warn(`[mock] ${method}`, args)
  if (method === 'ListDevices') return [] as T
  if (method === 'GetDeviceStats') return { total: 0, syslog_on: 0, backup_on: 0 } as T
  if (method === 'GetCollectorStatus') return { running: false } as T
  if (method === 'GetAppInfo') return { name: 'Network Collector', version: '2.0.0', mode: 'desktop' } as T
  return undefined as T
}

export default function App() {
  const [page, setPage] = useState<Page>('dashboard')
  const [appInfo, setAppInfo] = useState({ name: 'Network Collector', version: '2.0.0' })

  useEffect(() => {
    callGo<Record<string, string>>('GetAppInfo').then((info) => {
      if (info) {
        setAppInfo({
          name: info.name || 'Network Collector',
          version: info.version || '2.0.0',
        })
      }
    })
  }, [])

  const nav = [
    { id: 'dashboard' as Page, label: 'Обзор', icon: '◉' },
    { id: 'devices' as Page, label: 'Устройства', icon: '▦' },
    { id: 'syslog' as Page, label: 'Syslog', icon: '☰' },
    { id: 'backups' as Page, label: 'Резервные копии', icon: '◫' },
    { id: 'settings' as Page, label: 'Настройки', icon: '⚙' },
  ]

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="sidebar-logo">
          Network Collector
          <span>Управление инфраструктурой</span>
        </div>

        <nav className="nav">
          {nav.map((item) => (
            <button
              key={item.id}
              className={`nav-item ${page === item.id ? 'active' : ''}`}
              onClick={() => setPage(item.id)}
            >
              <span className="icon">{item.icon}</span>
              {item.label}
            </button>
          ))}
        </nav>

        <div className="sidebar-footer">
          v{appInfo.version}
        </div>
      </aside>

      <main className="main">
        <header className="topbar">
          <h1>
            {nav.find((n) => n.id === page)?.label ?? ''}
          </h1>
        </header>

        <div className="content">
          {page === 'dashboard' && <DashboardPage />}
          {page === 'devices' && <DevicesPage />}
          {page === 'syslog' && (
            <div className="empty">
              <p>Модуль Syslog — Этап 2</p>
            </div>
          )}
          {page === 'backups' && (
            <div className="empty">
              <p>Модуль резервных копий — Этап 3</p>
            </div>
          )}
          {page === 'settings' && (
            <div className="empty">
              <p>Настройки появятся позже</p>
            </div>
          )}
        </div>
      </main>
    </div>
  )
}
