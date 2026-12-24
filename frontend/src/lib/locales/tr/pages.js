/**
 * Turkish (tr) - Knowledge pages (wiki) translations
 *
 * Surfaces:
 *   - PagesView (left tree + editor pane)
 *   - PageMoveDialog
 *   - PagePermissionsDialog
 */
export default {
  pages: {
    // Sidebar / drilldown nav
    backWorkspace: 'Çalışma alanı',
    treeHeading: 'Sayfalar',
    addPageAria: 'Sayfa ekle',
    untitled: 'Adsız',
    treeLoading: 'Yükleniyor…',
    treeEmptyTitle: 'Henüz sayfa yok',
    treeEmptyDescription: 'İlk sayfanızı oluşturmak için yukarıdaki + düğmesini kullanın.',

    // Per-item kebab menu
    menuAddChild: 'Alt sayfa ekle',
    menuRename: 'Yeniden adlandır',
    menuMove: 'Taşı',
    menuPermissions: 'Yetkiler',
    menuHistory: 'Geçmiş',
    menuPrint: 'Yazdır',
    menuArchive: 'Arşivle',
    menuPromoteToRequirement: 'Gereksinime dönüştür',

    // Chrome-free print / save-to-PDF view (opened in a new tab)
    print: {
      button: 'Yazdır',
      back: 'Sayfaya dön',
      loading: 'Sayfa yazdırmaya hazırlanıyor…',
      error: 'Sayfa yüklenemedi.',
    },

    // Revision history drawer
    history: {
      title: 'Sürüm geçmişi',
      empty: 'Henüz sürüm yok.',
      loadError: 'Sürüm geçmişi yüklenemedi.',
      restoreTitle: '#{rev} numaralı sürüm geri yüklensin mi?',
      restoreMessage:
        'Bu işlem, geçerli sayfa içeriğini seçilen sürümün içeriğiyle değiştirir ve geri yüklemeyi kaydeden yeni bir sürüm oluşturur.',
      restoreConfirm: 'Geri yükle',
      restoreAction: '#{rev} sürümünü geri yükle',
      restoring: 'Geri yükleniyor…',
      restoredOK: '#{rev} numaralı sürüm geri yüklendi.',
      restoreError: 'Sürüm geri yüklenemedi.',
    },

    // Page pane
    pageLoading: 'Sayfa yükleniyor…',
    titlePlaceholder: 'Adsız',
    editorPlaceholder: 'Yazmaya başlayın…',
    tocHeading: 'Bu sayfada',
    tocAriaLabel: 'İçindekiler',

    overviewHeading: 'Son güncellenenler',
    overviewDescription: 'Üzerinde çalıştığınız sayfalara kaldığınız yerden devam edin.',
    overviewUpdated: 'Son güncelleme: {time}',
    overviewError: 'Sayfalar yüklenemedi',
    overviewEmptyTitle: 'Henüz sayfa yok',
    overviewEmptyDescription: 'Kenar çubuğundaki + düğmesiyle ilk sayfanızı oluşturun.',

    // Action buttons on the open page
    save: 'Kaydet',
    move: 'Taşı',
    permissions: 'Yetkiler',
    archive: 'Arşivle',

    // Auto-save status indicator next to the toolbar kebab
    statusSaving: 'Kaydediliyor…',
    statusSaved: 'Kaydedildi',
    statusUnsaved: 'Kaydedilmedi',
    statusError: 'Kaydedilemedi',

    // Public knowledge-base publication banner (green bar above the page)
    publiclyViewableBanner:
      'Herkes tarafından görüntülenebilir — bu sayfa bir portalın bilgi bankasında yayımlanıyor ve portal kullanıcıları tarafından okunabilir.',
    publiclyViewableBannerWithPortals:
      'Herkes tarafından görüntülenebilir — bu sayfa {portals} bilgi bankasında yayımlanıyor ve portal kullanıcıları tarafından okunabilir.',

    // Segmented Edit / Read mode toggle
    modeEdit: 'Düzenle',
    modeRead: 'Oku',
    modeAria: 'Görünüm modu',
    canvasWide: 'Tam genişlikte tuval kullan',
    canvasComfortable: 'Okunabilir genişlikte tuval kullan',

    // Error fallbacks
    errorLoadTree: 'Sayfalar yüklenemedi',
    errorLoadPage: 'Sayfa yüklenemedi',
    errorSave: 'Kaydedilemedi',
    errorCreate: 'Sayfa oluşturulamadı',
    errorArchive: 'Arşivlenemedi',

    // Discard / archive confirms
    discardTitle: 'Kaydedilmemiş değişiklikler atılsın mı?',
    discardMessage:
      'Geçerli sayfada kaydedilmemiş değişiklikleriniz var. Başka sayfaya geçerseniz kaybolacak.',
    discardConfirm: 'Değişiklikleri at',
    discardCancel: 'Düzenlemeye devam et',
    archiveTitle: '"{title}" arşivlensin mi?',
    archiveMessage:
      'Bu işlem sayfayı ve tüm alt sayfalarını arşivler. Bu işlem geri alınamaz.',
    archiveConfirm: 'Arşivle',

    // Archived pages list (admin-only full-page view opened from the sidebar header)
    archivedOpenAria: 'Arşivlenmiş sayfaları görüntüle',
    archivedHeading: 'Arşivlenmiş sayfalar',
    archivedSubtitle: 'Daha önce arşivlenen sayfaları inceleyin ve geri yükleyin.',
    archivedBack: 'Sayfalara dön',
    archivedEmpty: 'Arşivlenmiş sayfa yok',
    archivedColTitle: 'Başlık',
    archivedColArchivedAt: 'Arşivlenme',
    archivedColArchivedBy: 'Arşivleyen',
    archivedUnarchive: 'Arşivden çıkar',
    archivedUnarchiveTitle: '"{title}" arşivden çıkarılsın mı?',
    archivedUnarchiveMessage:
      'Sayfa, sayfa ağacında yeniden görünür. Üst sayfası hâlâ arşivdeyse, siz üst sayfayı da arşivden çıkarana kadar gizli kalır.',
    archivedUnarchiveConfirm: 'Arşivden çıkar',
    archivedUnarchiveOK: '"{title}" geri yüklendi',
    archivedLoadError: 'Arşivlenmiş sayfalar yüklenemedi',
    archivedUnarchiveError: 'Sayfa arşivden çıkarılamadı',

    // Move dialog
    moveTitle: '"{title}" sayfasını taşı',
    moveSubtitle:
      'Yeni üst sayfayı seçin. Geçerli sayfanın altındaki sayfalar döngü oluşturacağı için gizlenir.',
    moveWorkspaceLabel: 'Taşınacağı çalışma alanı',
    moveWorkspacePlaceholder: 'Çalışma alanı seçin…',
    moveParentLabel: 'Üst sayfa',
    moveSearchPlaceholder: 'Sayfalarda ara…',
    moveRoot: 'Çalışma alanı kökü',
    moveCrossWorkspaceSummary: 'Bu alt ağaçtaki sayfa sayısı: {count}.',
    moveCrossWorkspacePolicy:
      'Eşleşen etiketler korunur. Doğrudan verilen yetkiler, iş ilişkileri ve ajan becerilerindeki kullanımlar kaldırılır.',
    moveButton: 'Taşı',
    moveCancel: 'Vazgeç',
    errorLoadWorkspaces: 'Çalışma alanları yüklenemedi',
    errorMove: 'Taşınamadı',

    // Permissions dialog
    permsTitle: 'Sayfa yetkileri',
    permsEffectiveAccess: 'Geçerli erişiminiz: {level}',
    permsEffectiveAccessNone: 'yok',
    permsLoading: 'Yükleniyor…',
    permsInheritLabel: 'Yetkileri üst sayfalardan devral',
    permsInheritHint:
      'Devralma açıkken doğrudan verilmiş yetki yoksa çalışma alanı rol yetkileri geçerli olur. Yetki vermeden devralmayı kapatırsanız sayfaya yalnızca yöneticiler erişebilir.',
    permsExplicitGrants: 'Doğrudan verilen yetkiler',
    permsEmptyGrantsTitle: 'Bu sayfada doğrudan verilen yetki yok.',
    permsEmptyGrantsDescription: 'Devralma ve çalışma alanı rolleri yine geçerlidir.',
    permsColumnPrincipal: 'Yetki sahibi',
    permsColumnLevel: 'Düzey',
    permsRemove: 'Kaldır',
    permsRemoveTitle: 'Yetki kaldırılsın mı?',
    permsRemoveMessage: 'Bu yetki sayfadan kaldırılacak. Daha sonra yeniden ekleyebilirsiniz.',
    permsRemoveConfirm: 'Kaldır',
    permsRemoveCancel: 'Vazgeç',
    permsClose: 'Kapat',
    permsAdd: 'Ekle',
    permsPrincipalUser: 'Kullanıcı',
    permsPrincipalGroup: 'Grup',
    permsPrincipalRole: 'Rol',
    permsLevelView: 'Görüntüleme',
    permsLevelEdit: 'Düzenleme',
    permsLevelAdmin: 'Yönetim',
    permsPickUser: 'Kullanıcı seçin',
    permsPickGroup: 'Grup seçin',
    permsPickRole: 'Rol seçin',
    permsErrorNoPrincipal: 'Yetkiyi eklemeden önce bir yetki sahibi seçin',
    permsErrorLoad: 'Yetkiler yüklenemedi',
    permsErrorInherit: 'Devralma ayarı güncellenemedi',
    permsErrorGrant: 'Yetki eklenemedi',
    permsErrorRevoke: 'Yetki geri alınamadı',

    // Page labels (workspace-scoped, attach to pages only)
    labelsTitle: 'Etiketler',
    labelsAdd: 'Etiket ekle',
    labelsCreate: 'Etiket oluştur',
    labelsCreateNamed: '"{name}" oluştur',
    labelsSearchPlaceholder: 'Arayın veya oluşturun…',
    labelsFilterTitle: 'Etikete göre filtrele',
    labelsFilterPlaceholder: 'Sayfaları etikete göre filtreleyin',
    labelsFilterClear: 'Filtreyi temizle',
    labelsEmpty: 'Henüz etiket yok',
    labelsNameRequired: 'Etiket adı zorunlu',
    labelsDuplicate: 'Bu adda bir etiket zaten var',
    labelsDeleteConfirm: 'Bu etiket silinsin mi? Eklendiği tüm sayfalardan kaldırılır.',
    labelsDelete: 'Etiketi sil',
    labelsRemoveAria: '{name} etiketini kaldır',
    labelsErrorLoad: 'Etiketler yüklenemedi',
    labelsErrorSave: 'Etiket kaydedilemedi',
    labelsErrorAttach: 'Etiket eklenemedi',
    labelsErrorDetach: 'Etiket kaldırılamadı',

    // Sidebar title search
    searchAria: 'Sayfalarda ara',
    searchPlaceholder: 'Sayfalarda ara…',
    searchClear: 'Aramayı temizle',

    // Sidebar tree expand/collapse
    toggleSubtreeAria: '{title} alt sayfalarını aç/kapat',
    expandAllAria: 'Tümünü genişlet',
    collapseAllAria: 'Tümünü daralt',

    // Linked work items button + popover (top-right on page detail)
    workItemsButton: 'İşler',
    workItemsAria: 'İlişkili işleri göster',
    workItemsEmpty: 'Henüz bu sayfayla ilişkili iş yok',
    workItemsLoading: 'İşler yükleniyor…',
    workItemsTitle: 'İşler',
    addWorkItem: 'İş ekle',
    addWorkItemCancel: 'Vazgeç',
    addWorkItemSearchPlaceholder: 'İşlerde ara…',
    removeWorkItemLink: 'İş ilişkisini kaldır',
    workItemsErrorLoad: 'İlişkili işler yüklenemedi',
    workItemsErrorLink: 'İş ilişkilendirilemedi',
    workItemsErrorUnlink: 'İş ilişkisi kaldırılamadı',
  },
};
