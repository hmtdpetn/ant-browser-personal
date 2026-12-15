import { DatabaseBackup, Download, FolderOpen, Upload } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { Button, Modal } from '../../../shared/components'

interface Props {
  open: boolean
  runningCount: number
  selectedIds: string[]
  selectedExporting: boolean
  loadingMode: 'export' | 'import-merge' | 'none'
  onClose: () => void
  onExportSelected: () => void
  onExportFull: () => void
  onImportMerge: () => void
}
export function BrowserBackupModal({
  open,
  runningCount,
  selectedIds,
  selectedExporting,
  loadingMode,
  onClose,
  onExportSelected,
  onExportFull,
  onImportMerge,
}: Props) {
  const navigate = useNavigate()
  const busy = loadingMode !== 'none' || selectedExporting
  const go = (selected: boolean) => {
    onClose()
    navigate('/maintenance/backups', { state: selected ? { selectedIds } : null })
  }
  return (
    <Modal open={open} title="备份与导入" onClose={onClose} closable={!busy} width="620px">
      <div className="personal-dialog">
        <div className="ps-panel">
          <span className="ps-actions ps-strong">
            <DatabaseBackup size={18} />
            本地备份
          </span>
          <p className="ps-support">新建、定时备份或按实例恢复。覆盖前可预览，替换的原实例保留在回收站。</p>
          <div className="ps-actions">
            <Button onClick={() => go(false)} disabled={busy}>
              <FolderOpen size={16} />
              管理备份
            </Button>
            <Button onClick={() => go(true)} disabled={busy || !selectedIds.length} variant="secondary">
              备份选中 ({selectedIds.length})
            </Button>
          </div>
        </div>
        <div>
          <h3>迁移与旧格式</h3>
          <p className="ps-sub my-2">
            导出选中的独立实例包，或使用包含内核文件的旧版全量 ZIP。旧版 ZIP 仅支持合并导入。
          </p>
          <div className="ps-actions">
            <Button
              size="sm"
              variant="secondary"
              onClick={onExportSelected}
              loading={selectedExporting}
              disabled={busy || !selectedIds.length}
            >
              <Download size={14} />
              导出实例包
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={onExportFull}
              loading={loadingMode === 'export'}
              disabled={busy || runningCount > 0}
            >
              导出旧版 ZIP
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={onImportMerge}
              loading={loadingMode === 'import-merge'}
              disabled={busy || runningCount > 0}
            >
              <Upload size={14} />
              合并旧版 ZIP
            </Button>
          </div>
        </div>
        {runningCount > 0 && (
          <p className="ps-note">仍有 {runningCount} 个实例运行中。可使用轻量备份，或仅备份已停止的实例。</p>
        )}
      </div>
    </Modal>
  )
}
