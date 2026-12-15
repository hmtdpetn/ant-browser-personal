import { useState } from 'react'
import { ChevronLeft, Copy, Database } from 'lucide-react'
import { Button, Modal } from '../../shared/components'
import { dateTime, type Choice, type Preview } from './api'

interface Props {
  preview: Preview
  onClose: () => void
  onRestore: (all: boolean, choices: Choice[]) => void
}

export function RestoreDialog({ preview, onClose, onRestore }: Props) {
  const { record, rows, canRestoreAll } = preview
  const [all, setAll] = useState(record.kind === 'light')
  const [review, setReview] = useState(false)
  const [ack, setAck] = useState(false)
  const [choices, setChoices] = useState<Choice[]>(() =>
    rows.map((r) => ({ id: r.id, action: 'skip', name: '' })),
  )
  const [filter, setFilter] = useState('')
  const change = (id: string, patch: Partial<Choice>) =>
    setChoices((list) => list.map((c) => (c.id === id ? { ...c, ...patch } : c)))
  const selected = choices.filter((c) => c.action !== 'skip')
  const replaced = selected.filter((c) => c.action === 'replace').length
  const valid = all ? canRestoreAll : selected.length > 0
  const destructive = all || replaced > 0
  const next = () => {
    if (!review) {
      setAck(false)
      setReview(true)
      return
    }
    onRestore(all, all ? [] : selected)
  }
  return (
    <Modal
      open
      width="780px"
      title={review ? '确认恢复范围' : '预览本地备份'}
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={() => (review ? setReview(false) : onClose())}>
            {review && <ChevronLeft size={15} />}
            {review ? '返回选择' : '取消'}
          </Button>
          <Button
            variant={review && destructive ? 'danger' : 'primary'}
            disabled={!valid || (review && !ack)}
            onClick={next}
          >
            {review ? (all ? '准备重启后恢复' : '校验并恢复') : '下一步'}
          </Button>
        </>
      }
    >
      <div className="personal-dialog">
        <div className="ps-bar">
          <div>
            <div className="ps-strong">
              {record.name} · {dateTime(record.createdAt)}
            </div>
            <p className="ps-sub">
              个人版 {record.appVersion} · {record.count} 个实例 · {record.files.toLocaleString()} 个文件
            </p>
          </div>
          <span className="ps-badge">第 {review ? '2' : '1'} 步 / 共 2 步</span>
        </div>
        {!review && record.kind === 'full' && canRestoreAll && (
          <div className="ps-tabs justify-self-start">
            <button className="ps-tab" aria-pressed={!all} onClick={() => setAll(false)}>
              按实例恢复
            </button>
            <button className="ps-tab" aria-pressed={all} onClick={() => setAll(true)}>
              整库恢复
            </button>
          </div>
        )}
        {all ? (
          <>
            <div className="ps-note ps-warn">
              {!canRestoreAll
                ? '当前存储路径不支持整库恢复。请使用便携目录并检查备份来源。'
                : record.kind === 'light'
                  ? '将替换配置和数据库。浏览器目录保持原样，备份之后新建的实例可能不再显示在列表中。'
                  : '将替换当前配置、数据库和 data 目录，包括所有实例记录。备份之后的改动仅保留在恢复前副本中。'}
            </div>
            <div className="ps-panel">
              <span className="ps-actions ps-strong">
                <Database size={16} /> 完全退出控制器并重新打开后生效
              </span>
              <p className="ps-sub">
                校验完成后暂时禁止启动实例，重启前可取消。原始文件保留在 backups / before-restore 目录中。
              </p>
            </div>
            {!review && rows.length > 0 && (
              <div className="ps-list">
                {rows.map((r) => (
                  <div className="ps-row" key={r.id}>
                    <span>{r.name}</span>
                    <span className="ps-sub">{r.conflict ? '本机已有' : '新增'}</span>
                  </div>
                ))}
              </div>
            )}
          </>
        ) : review ? (
          <>
            <div className="ps-panel">
              <span className="ps-strong">
                恢复 {selected.length} 个，跳过 {rows.length - selected.length} 个
              </span>
              <p className="ps-support">
                新建或复制 {selected.length - replaced} 个实例，替换 {replaced}{' '}
                个。恢复的实例使用新的独立目录。
              </p>
              <div className="ps-list">
                {selected.map((c) => (
                  <div key={c.id} className="ps-row">
                    <span>{c.name.trim() || rows.find((r) => r.id === c.id)?.name}</span>
                    <span className="ps-badge">{c.action === 'replace' ? '替换' : '新建副本'}</span>
                  </div>
                ))}
              </div>
            </div>
            {replaced > 0 && (
              <p className="ps-note ps-warn">替换时，原实例会移入回收站，原目录与文件仍保留。</p>
            )}
          </>
        ) : (
          <>
            <div className="ps-bar">
              <input
                className="ps-input"
                style={{ width: 220 }}
                placeholder="搜索备份中的实例"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
              <div className="ps-actions">
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() =>
                    setChoices(rows.map((r) => ({ id: r.id, action: r.hasData ? 'copy' : 'skip', name: '' })))
                  }
                >
                  <Copy size={14} /> 全部建副本
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setChoices(rows.map((r) => ({ id: r.id, action: 'skip', name: '' })))}
                >
                  全部跳过
                </Button>
              </div>
            </div>
            <div className="ps-list" style={{ maxHeight: '42vh' }}>
              {rows.map(
                (r, i) =>
                  r.name.toLowerCase().includes(filter.toLowerCase()) && (
                    <div className="ps-row" key={r.id}>
                      <div className="min-w-0 flex-1">
                        <div className="truncate ps-strong" title={r.name}>
                          {r.name}
                        </div>
                        <p className="ps-sub">
                          {!r.hasData
                            ? '没有独立数据目录'
                            : r.conflict
                              ? '本机已有同名或同编号实例'
                              : '可作为新实例导入'}
                        </p>
                      </div>
                      {choices[i].action === 'copy' && (
                        <input
                          style={{ width: 190 }}
                          className="ps-input"
                          placeholder="可填写新名称"
                          value={choices[i].name}
                          onChange={(e) => change(r.id, { name: e.target.value })}
                        />
                      )}
                      <select
                        className="ps-input"
                        aria-label={r.name + ' 的恢复方式'}
                        disabled={!r.hasData}
                        style={{ width: 140 }}
                        value={choices[i].action}
                        onChange={(e) =>
                          change(r.id, { action: e.target.value as Choice['action'], name: '' })
                        }
                      >
                        <option value="skip">跳过</option>
                        <option value="copy">{r.conflict ? '新建副本' : '新建实例'}</option>
                        {r.canReplace && <option value="replace">替换原实例</option>}
                      </select>
                    </div>
                  ),
              )}
              {rows.length === 0 && <div className="ps-empty">未找到可单独恢复的实例</div>}
            </div>
            <div className="ps-sub">
              已选 {selected.length} 个 ·
              同名实例默认跳过。单独恢复不会复制内核和插件安装包，动态策略需重新指定。
            </div>
          </>
        )}
        {review && (
          <label className="ps-check">
            <input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} />
            我信任此备份来源，已确认恢复范围并停止所有实例
          </label>
        )}
      </div>
    </Modal>
  )
}
