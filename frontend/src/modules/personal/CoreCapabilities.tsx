import { useEffect, useState } from 'react'
import { ListChecks } from 'lucide-react'
import { Button, Modal } from '../../shared/components'
import { fetchBrowserProfiles, fetchBrowserProfileFingerprintMatrix } from '../browser/api/profiles'
import type { BrowserCore, BrowserFingerprintCapabilityReport, BrowserProfile } from '../browser/types'

export function CoreCapabilities({ cores, defaults }: { cores: BrowserCore[]; defaults: string[] }) {
  const [open, setOpen] = useState(false)
  const [core, setCore] = useState('')
  const [profile, setProfile] = useState('')
  const [profiles, setProfiles] = useState<BrowserProfile[]>([])
  const [report, setReport] = useState<BrowserFingerprintCapabilityReport>()
  const [error, setError] = useState('')
  useEffect(() => {
    if (!open) return
    let current = true
    fetchBrowserProfiles()
      .then((rows) => {
        if (current) setProfiles(rows)
      })
      .catch((e) => {
        if (current) setError(String(e))
      })
    return () => {
      current = false
    }
  }, [open])
  useEffect(() => {
    if (!open || !core) return
    let current = true
    const source = profiles.find((p) => p.profileId === profile)
    setReport(undefined)
    setError('')
    fetchBrowserProfileFingerprintMatrix(profile, core, source?.fingerprintArgs || defaults || [])
      .then((value) => {
        if (current) setReport(value)
      })
      .catch((e) => {
        if (current) setError(String(e))
      })
    return () => {
      current = false
    }
  }, [open, profiles, profile, core, defaults])
  return (
    <>
      <Button
        size="sm"
        variant="secondary"
        disabled={!cores.length}
        onClick={() => {
          setProfile('')
          setCore((cores.find((c) => c.isDefault) || cores[0])?.coreId || 'default')
          setOpen(true)
        }}
      >
        <ListChecks size={15} />
        能力表
      </Button>
      <Modal open={open} onClose={() => setOpen(false)} title="内核能力与参数兼容性" width="880px">
        <div className="personal-dialog">
          <div className="ps-columns">
            <label className="ps-field">
              查看内核
              <select className="ps-input" value={core} onChange={(e) => setCore(e.target.value)}>
                {cores.map((c) => (
                  <option key={c.coreId} value={c.coreId}>
                    {c.coreName}
                    {c.isDefault ? '（默认）' : ''}
                  </option>
                ))}
              </select>
            </label>
            <label className="ps-field">
              参数来源
              <select className="ps-input" value={profile} onChange={(e) => setProfile(e.target.value)}>
                <option value="">全局默认参数</option>
                {profiles.map((p) => (
                  <option key={p.profileId} value={p.profileId}>
                    {p.profileName}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {error && <div className="ps-note ps-warn">{error}</div>}
          {report && (
            <>
              <div className="ps-bar">
                <span className="ps-strong">
                  {report.coreName || '所选内核'} · {report.chromeVersion || '版本未知'}
                </span>
                <span className="ps-sub">按当前版本规则预览，不启动浏览器、不改配置</span>
              </div>
              {!!report.warnings?.length && (
                <ul className="ps-note ps-warn">
                  {report.warnings.map((w, i) => (
                    <li key={i}>{w}</li>
                  ))}
                </ul>
              )}
              <div className="ps-card overflow-auto">
                <table className="ps-table">
                  <thead>
                    <tr>
                      <th>能力</th>
                      <th>配置参数</th>
                      <th>启动参数</th>
                      <th>处理方式</th>
                    </tr>
                  </thead>
                  <tbody>
                    {report.rows?.map((r, i) => (
                      <tr key={i}>
                        <td className="min-w-[110px]">{r.capability}</td>
                        <td className="break-all font-mono text-xs">{r.inputArg || '—'}</td>
                        <td className="break-all font-mono text-xs">{r.runtimeArg || '—'}</td>
                        <td className="min-w-[148px]">
                          <span className="ps-badge">{r.action}</span>
                          {r.note && <div className="ps-sub mt-1">{r.note}</div>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {!report.rows?.length && <div className="ps-empty">没有需要适配的参数</div>}
              </div>
            </>
          )}
          {!report && !error && <div className="ps-empty">读取内核信息…</div>}
        </div>
      </Modal>
    </>
  )
}
