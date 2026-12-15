package browser

import (
	"ant-chrome/backend/internal/logger"
	"os/exec"
	"strings"
	"time"
)

// InitData 初始化浏览器数据
func (m *Manager) InitData() {
	m.Mutex.Lock()
	defer m.Mutex.Unlock()
	if m.Profiles == nil {
		m.Profiles = make(map[string]*Profile)
	}
	if m.BrowserProcesses == nil {
		m.BrowserProcesses = make(map[string]*exec.Cmd)
	}
	if m.XrayBridges == nil {
		m.XrayBridges = make(map[string]*XrayBridge)
	}
	m.MigrateConfig()
	if len(m.Profiles) > 0 {
		return
	}
	m.loadProfiles()
}

func (m *Manager) loadProfiles() {
	log := logger.New("Browser")

	if m.ProfileDAO != nil {
		profiles, err := m.ProfileDAO.List()
		if err != nil {
			log.Error("从数据库加载实例配置失败，已阻止配置回写", logger.F("error", err))
			return
		} else {
			for _, p := range profiles {
				p.CoreId = normalizeProfileCoreID(p.CoreId)
				p.FingerprintArgs = upgradeLegacyMinimalFingerprintArgs(p.FingerprintArgs)
				m.Profiles[p.ProfileId] = p
			}
			if len(profiles) > 0 {
				log.Info("实例配置从数据库加载完成", logger.F("count", len(profiles)))
			} else {
				log.Info("实例表为空，用户可手动创建新实例")
			}
			return
		}
	}

	if len(m.Config.Browser.Profiles) == 0 {
		log.Info("实例配置为空，用户可手动创建新实例")
		return
	}
	now := time.Now().Format(time.RFC3339)
	for _, item := range m.Config.Browser.Profiles {
		profileId := strings.TrimSpace(item.ProfileId)
		if profileId == "" {
			continue
		}
		createdAt := strings.TrimSpace(item.CreatedAt)
		if createdAt == "" {
			createdAt = now
		}
		updatedAt := strings.TrimSpace(item.UpdatedAt)
		if updatedAt == "" {
			updatedAt = createdAt
		}
		m.Profiles[profileId] = &Profile{
			ProfileId:          profileId,
			ProfileName:        item.ProfileName,
			UserDataDir:        item.UserDataDir,
			CoreId:             normalizeProfileCoreID(item.CoreId),
			RestoreLastSession: NormalizeRestoreLastSessionMode(item.RestoreLastSession),
			FingerprintArgs:    upgradeLegacyMinimalFingerprintArgs(item.FingerprintArgs),
			ProxyId:            item.ProxyId,
			ProxyConfig:        item.ProxyConfig,
			ProxyBindSourceID:  item.ProxyBindSourceID,
			ProxyBindSourceURL: item.ProxyBindSourceURL,
			ProxyBindName:      item.ProxyBindName,
			ProxyBindUpdatedAt: item.ProxyBindUpdatedAt,
			MemoryLimitMB:      normalizeMemoryLimitMB(item.MemoryLimitMB),
			LaunchArgs:         append([]string{}, item.LaunchArgs...),
			Tags:               append([]string{}, item.Tags...),
			Keywords:           append([]string{}, item.Keywords...),
			Running:            false,
			DebugPort:          0,
			Pid:                0,
			LastError:          "",
			CreatedAt:          createdAt,
			UpdatedAt:          updatedAt,
		}
	}
	log.Info("浏览器配置从文件加载完成", logger.F("count", len(m.Profiles)))
}

// SaveProfiles is reserved for true bulk operations. The caller owns Mutex.
func (m *Manager) SaveProfiles() error {
	log := logger.New("Browser")
	if m.ProfileDAO != nil {
		batch := make([]*Profile, 0, len(m.Profiles))
		for _, p := range m.Profiles {
			batch = append(batch, p)
		}
		return m.PersistChanges(batch)
	}
	profiles := make([]ProfileConfig, 0, len(m.Profiles))
	for _, profile := range m.Profiles {
		profiles = append(profiles, ProfileConfig{
			ProfileId:          profile.ProfileId,
			ProfileName:        profile.ProfileName,
			UserDataDir:        profile.UserDataDir,
			CoreId:             normalizeProfileCoreID(profile.CoreId),
			RestoreLastSession: NormalizeRestoreLastSessionMode(profile.RestoreLastSession),
			FingerprintArgs:    append([]string{}, profile.FingerprintArgs...),
			ProxyId:            profile.ProxyId,
			ProxyConfig:        profile.ProxyConfig,
			ProxyBindSourceID:  profile.ProxyBindSourceID,
			ProxyBindSourceURL: profile.ProxyBindSourceURL,
			ProxyBindName:      profile.ProxyBindName,
			ProxyBindUpdatedAt: profile.ProxyBindUpdatedAt,
			MemoryLimitMB:      normalizeMemoryLimitMB(profile.MemoryLimitMB),
			LaunchArgs:         append([]string{}, profile.LaunchArgs...),
			Tags:               append([]string{}, profile.Tags...),
			Keywords:           append([]string{}, profile.Keywords...),
			CreatedAt:          profile.CreatedAt,
			UpdatedAt:          profile.UpdatedAt,
		})
	}
	m.Config.Browser.Profiles = profiles
	if err := m.Config.Save(m.ResolveRelativePath("config.yaml")); err != nil {
		log.Error("浏览器配置持久化失败", logger.F("error", err))
		return err
	}
	log.Info("浏览器配置持久化成功（文件）", logger.F("count", len(profiles)))
	return nil
}

// PersistChanges persists a batch before publishing its copies to the live map.
// The fallback supports the legacy config store and test stores.
func (m *Manager) PersistChanges(batch []*Profile) error {
	if len(batch) == 0 {
		return nil
	}
	for _, p := range batch {
		p.CoreId = normalizeProfileCoreID(p.CoreId)
	}
	if m.ProfileDAO == nil {
		before := m.Profiles
		clone := make(map[string]*Profile, len(before)+len(batch))
		for k, v := range before {
			clone[k] = v
		}
		for _, p := range batch {
			clone[p.ProfileId] = p
		}
		m.Profiles = clone
		defer func() { m.Profiles = before }()
		return m.SaveProfiles()
	}
	if len(batch) == 1 {
		return m.ProfileDAO.Upsert(batch[0])
	}
	if dao, ok := m.ProfileDAO.(interface{ UpsertMany([]*Profile) error }); ok {
		return dao.UpsertMany(batch)
	}
	for _, p := range batch {
		if err := m.ProfileDAO.Upsert(p); err != nil {
			return err
		}
	}
	return nil
}
func (m *Manager) addProfile(p *Profile) error {
	if err := m.PersistChanges([]*Profile{p}); err != nil {
		return err
	}
	m.Profiles[p.ProfileId] = p
	return nil
}
