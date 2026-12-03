import { useEffect, useState, useCallback } from 'react'
import { callGo } from '../App'

interface Device {
  id: number
  name: string
  ip_address: string
  manufacturer: string
  model: string
  description: string
  city: string
  organization: string
  building: string
  floor: string
  room: string
  syslog_enabled: boolean
  backup_enabled: boolean
  backup_protocol: string
  created_at: string
  updated_at: string
  last_syslog_at: string
  last_backup_at: string
}

const emptyDevice = (): Device => ({
  id: 0,
  name: '',
  ip_address: '',
  manufacturer: '',
  model: '',
  description: '',
  city: '',
  organization: '',
  building: '',
  floor: '',
  room: '',
  syslog_enabled: false,
  backup_enabled: false,
  backup_protocol: '',
  created_at: '',
  updated_at: '',
  last_syslog_at: '',
  last_backup_at: '',
})

export default function DevicesPage() {
  const [devices, setDevices] = useState<Device[]>([])
  const [loading, setLoading] = useState(true)
  const [search, setSearch] = useState('')
  const [editing, setEditing] = useState<Device | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const list = await callGo<Device[]>('ListDevices')
      setDevices(list || [])
    } catch (e: any) {
      setError(e?.message || String(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  const filtered = devices.filter((d) => {
    if (!search.trim()) return true
    const q = search.toLowerCase()
    return (
      d.name.toLowerCase().includes(q) ||
      d.ip_address.includes(q) ||
      d.manufacturer.toLowerCase().includes(q) ||
      d.model.toLowerCase().includes(q) ||
      d.city.toLowerCase().includes(q) ||
      d.organization.toLowerCase().includes(q)
    )
  })

  const openNew = () => {
    setIsNew(true)
    setEditing(emptyDevice())
    setError('')
  }

  const openEdit = (d: Device) => {
    setIsNew(false)
    setEditing({ ...d })
    setError('')
  }

  const closeModal = () => {
    setEditing(null)
    setError('')
  }

  const save = async () => {
    if (!editing) return
    setSaving(true)
    setError('')
    try {
      if (isNew) {
        await callGo('CreateDevice', editing)
      } else {
        await callGo('UpdateDevice', editing)
      }
      closeModal()
      await load()
    } catch (e: any) {
      setError(e?.message || String(e))
    } finally {
      setSaving(false)
    }
  }

  const remove = async (id: number) => {
    if (!confirm('Удалить устройство? Данные Syslog и бэкапов сохранятся как «неизвестные».')) return
    try {
      await callGo('DeleteDevice', id)
      await load()
    } catch (e: any) {
      alert(e?.message || String(e))
    }
  }

  return (
    <div>
      <div className="page-title">Устройства</div>
      <div className="page-subtitle">Реестр сетевого оборудования</div>

      <div className="toolbar">
        <input
          className="search-input"
          placeholder="Поиск по имени, IP, модели…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <div className="spacer" />
        <button className="btn-primary" onClick={openNew}>
          + Добавить
        </button>
      </div>

      {loading ? (
        <div className="text-muted">Загрузка…</div>
      ) : filtered.length === 0 ? (
        <div className="empty">
          <p>{search ? 'Ничего не найдено' : 'Устройств пока нет'}</p>
          {!search && (
            <button className="btn-primary mt-4" onClick={openNew}>
              Добавить первое устройство
            </button>
          )}
        </div>
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Название</th>
                <th>IP-адрес</th>
                <th>Производитель / Модель</th>
                <th>Расположение</th>
                <th>Syslog</th>
                <th>Backup</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((d) => (
                <tr key={d.id}>
                  <td>
                    <div style={{ fontWeight: 500 }}>{d.name}</div>
                    {d.description && (
                      <div className="text-muted" style={{ fontSize: 12 }}>{d.description}</div>
                    )}
                  </td>
                  <td className="mono">{d.ip_address}</td>
                  <td>
                    {[d.manufacturer, d.model].filter(Boolean).join(' · ') || '—'}
                  </td>
                  <td className="text-secondary" style={{ fontSize: 12.5 }}>
                    {[d.city, d.organization, d.building, d.floor, d.room]
                      .filter(Boolean)
                      .join(' / ') || '—'}
                  </td>
                  <td>
                    <span className={`badge ${d.syslog_enabled ? 'badge-ok' : 'badge-off'}`}>
                      {d.syslog_enabled ? 'вкл' : 'выкл'}
                    </span>
                  </td>
                  <td>
                    <span className={`badge ${d.backup_enabled ? 'badge-ok' : 'badge-off'}`}>
                      {d.backup_enabled ? (d.backup_protocol || 'вкл') : 'выкл'}
                    </span>
                  </td>
                  <td>
                    <div className="flex gap-2">
                      <button className="btn-ghost" onClick={() => openEdit(d)}>
                        Изменить
                      </button>
                      <button className="btn-ghost" style={{ color: 'var(--danger)' }} onClick={() => remove(d.id)}>
                        Удалить
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Modal */}
      {editing && (
        <div className="modal-backdrop" onClick={closeModal}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>{isNew ? 'Новое устройство' : 'Редактирование'}</h2>
              <button className="btn-ghost" onClick={closeModal}>✕</button>
            </div>
            <div className="modal-body">
              {error && (
                <div style={{
                  background: 'var(--danger-bg)',
                  color: 'var(--danger)',
                  padding: '10px 14px',
                  borderRadius: 6,
                  marginBottom: 16,
                  fontSize: 13
                }}>
                  {error}
                </div>
              )}

              <div className="form-grid">
                <div>
                  <label>Название *</label>
                  <input
                    value={editing.name}
                    onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                    placeholder="SW-Core-01"
                  />
                </div>
                <div>
                  <label>IP-адрес *</label>
                  <input
                    value={editing.ip_address}
                    onChange={(e) => setEditing({ ...editing, ip_address: e.target.value })}
                    placeholder="10.0.0.1"
                  />
                </div>
                <div>
                  <label>Производитель</label>
                  <input
                    value={editing.manufacturer}
                    onChange={(e) => setEditing({ ...editing, manufacturer: e.target.value })}
                    placeholder="Eltex / D-Link"
                  />
                </div>
                <div>
                  <label>Модель</label>
                  <input
                    value={editing.model}
                    onChange={(e) => setEditing({ ...editing, model: e.target.value })}
                  />
                </div>
                <div className="full">
                  <label>Описание</label>
                  <input
                    value={editing.description}
                    onChange={(e) => setEditing({ ...editing, description: e.target.value })}
                  />
                </div>
                <div>
                  <label>Город</label>
                  <input
                    value={editing.city}
                    onChange={(e) => setEditing({ ...editing, city: e.target.value })}
                  />
                </div>
                <div>
                  <label>Организация</label>
                  <input
                    value={editing.organization}
                    onChange={(e) => setEditing({ ...editing, organization: e.target.value })}
                  />
                </div>
                <div>
                  <label>Корпус</label>
                  <input
                    value={editing.building}
                    onChange={(e) => setEditing({ ...editing, building: e.target.value })}
                  />
                </div>
                <div>
                  <label>Этаж</label>
                  <input
                    value={editing.floor}
                    onChange={(e) => setEditing({ ...editing, floor: e.target.value })}
                  />
                </div>
                <div>
                  <label>Помещение</label>
                  <input
                    value={editing.room}
                    onChange={(e) => setEditing({ ...editing, room: e.target.value })}
                  />
                </div>
                <div>
                  <label>Протокол backup</label>
                  <select
                    value={editing.backup_protocol}
                    onChange={(e) => setEditing({ ...editing, backup_protocol: e.target.value })}
                  >
                    <option value="">—</option>
                    <option value="TFTP">TFTP</option>
                    <option value="FTP">FTP</option>
                    <option value="SFTP">SFTP</option>
                    <option value="SCP">SCP</option>
                  </select>
                </div>

                <div className="full" style={{ display: 'flex', gap: 24, paddingTop: 8 }}>
                  <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={editing.syslog_enabled}
                      onChange={(e) => setEditing({ ...editing, syslog_enabled: e.target.checked })}
                      style={{ width: 'auto' }}
                    />
                    Принимать Syslog
                  </label>
                  <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={editing.backup_enabled}
                      onChange={(e) => setEditing({ ...editing, backup_enabled: e.target.checked })}
                      style={{ width: 'auto' }}
                    />
                    Принимать Backup
                  </label>
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button className="btn-secondary" onClick={closeModal} disabled={saving}>
                Отмена
              </button>
              <button className="btn-primary" onClick={save} disabled={saving}>
                {saving ? 'Сохранение…' : 'Сохранить'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
