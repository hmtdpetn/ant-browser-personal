package backend

import (
	"ant-chrome/backend/internal/browser"
	"errors"
)

func (a *App) PersonalExtensionScopes() ([]browser.ExtensionScope, error) {
	dao, ok := a.browserMgr.ExtensionDAO.(*browser.SQLiteExtensionDAO)
	if !ok {
		return nil, errors.New("插件管理需要本地数据库")
	}
	return dao.Scopes()
}
func (a *App) PersonalExtensionAssign(id, mode string, profiles []string) error {
	dao, ok := a.browserMgr.ExtensionDAO.(*browser.SQLiteExtensionDAO)
	if !ok {
		return errors.New("插件管理需要本地数据库")
	}
	return dao.SaveScope(id, mode, profiles)
}
