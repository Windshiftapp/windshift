/**
 * Analytics translations for English locale.
 */
export default {
  analytics: {
    title: 'Analiz',
    subtitle: 'Teslimatın durumu ve akışı; dönem tanımlamanız gerekmez',
    loading: 'Analiz yükleniyor...',
    noData: 'Veri yok',
    errorTitle: 'Analiz yüklenemedi',
    unsupportedVersion:
      'Sunucu, desteklenmeyen bir analiz biçimi döndürdü. Dağıtım bittikten sonra sayfayı yenileyin.',
    collectionLoadError:
      'Koleksiyonlar yüklenemedi. Analizde çalışma alanındaki tüm işler gösteriliyor.',
    retry: 'Yeniden dene',
    dateRange: 'Tarih aralığı',
    collection: 'Koleksiyon',
    allItems: 'Çalışma alanındaki tüm işler',
    from: 'Başlangıç',
    to: 'Bitiş',
    daysValue: '{value} gün',
    items_one: '{count} iş',
    items_other: '{count} iş',
    range: {
      last30Days: 'Son 30 gün',
      last12Weeks: 'Son 12 hafta',
      last6Months: 'Son 6 ay',
      lastYear: 'Son bir yıl',
      custom: 'Özel',
    },
    validation: {
      invalid: 'Geçerli bir başlangıç ve bitiş tarihi girin.',
      reversed: 'Başlangıç tarihi bitiş tarihinden sonra olamaz.',
      too_long: '366 gün veya daha kısa bir tarih aralığı seçin.',
    },
    scope: {
      summary: 'Şu anda {items} iş · {from}–{to}',
      currentWorkspace: 'Çalışma alanının güncel iş kümesi',
      currentWorkspaceNote:
        'Tarih aralığı akış ve teslimat grafiklerine uygulanır; sağlık ve yaşlanma verileri anlık durumu gösterir. Geçmişe dönük grafikler bugün bu çalışma alanında bulunan işleri kullanır. Taşınan veya silinen işler dahil edilmez.',
      currentCollection: 'Koleksiyonun güncel iş kümesi',
      currentCollectionNote:
        'Tarih aralığı akış ve teslimat grafiklerine uygulanır; sağlık ve yaşlanma verileri anlık durumu gösterir. Geçmişe dönük grafikler bugün bu koleksiyonla eşleşen işleri kullanır. Koleksiyonu değiştirmek iş kümesini değiştirebilir.',
    },
    health: {
      title: 'İlgilenilmesi gerekenler',
      description: 'Daha yakından bakılması gerektiğine dair sinyal veren, henüz bitmemiş işler.',
      unfinished: 'Bitmemiş',
      overdue: 'Gecikmiş',
      stale: 'Hareketsiz',
      staleHint: '{days} günden uzun süredir hareket yok',
      unassigned: 'Atanmamış',
      withoutPriority: 'Önceliksiz',
      withoutEstimate: 'Tahminsiz',
      attentionItems: 'İncelenecek işler',
      item: 'İş',
      status: 'Durum',
      age: 'Yaş',
      signals: 'Sinyaller',
      flags: {
        overdue: 'Gecikmiş',
        stale: 'Hareketsiz',
        unassigned: 'Atanmamış',
        without_priority: 'Önceliksiz',
        without_estimate: 'Tahminsiz',
      },
      allClear: 'Şu anda dikkat sinyaliyle eşleşen bitmemiş iş yok.',
    },
    throughput: {
      title: 'Oluşturulan ve tamamlanan',
      description:
        'Haftalık gelen işler ve ilk tamamlanmalar. Bir işi yeniden açmak ilk tamamlanma kaydını değiştirmez.',
      created: 'Oluşturulan',
      completed: 'Tamamlanan',
      net: 'Net değişim',
      average: 'Haftalık ort. tamamlanan',
      period: 'Zaman aralığı',
      definition: 'Tamamlanma, tamamlandı sayılan bir duruma ilk geçiştir.',
    },
    aging: {
      title: 'Devam eden işlerin yaşı',
      description: 'Henüz bitmemiş işlerin ne kadar süredir açık olduğu.',
      total: 'Etkin işler',
      median: 'Ortanca yaş',
      p85: '85. yüzdelik dilim',
      ageBand: 'Yaş aralığı',
      itemCount: 'İşler',
      byStatus: 'Duruma göre yaş',
      oldest: 'En eski bitmemiş işler',
      status: 'Durum',
      noActive: 'Bu kapsamda bitmemiş iş yok.',
      buckets: {
        '0_7': '0–7 gün',
        '8_14': '8–14 gün',
        '15_30': '15–30 gün',
        '31_60': '31–60 gün',
        '61_plus': '61+ gün',
      },
    },
    deliveryTime: {
      title: 'Teslim süresi',
      description: 'Oluşturmadan ilk tamamlanmaya kadar geçen süre; tamamlanma haftasına göre gruplanır.',
      analyzed: 'Tamamlanan işler',
      average: 'Ortalama',
      median: 'Ortanca',
      p85: '85. yüzdelik dilim',
      period: 'Tamamlanma haftası',
      completed: 'Tamamlanan',
      slowest: 'En uzun teslim süreleri',
      completedDate: 'İlk tamamlanma',
      duration: 'Teslim süresi',
      missingHistory: 'Şu anda tamamlanmış {count} iş, tamamlanma geçmişi eksik olduğu için hariç tutuldu.',
      missingHistory_one:
        'Şu anda tamamlanmış {count} iş, tamamlanma geçmişi eksik olduğu için hariç tutuldu.',
      missingHistory_other:
        'Şu anda tamamlanmış {count} iş, tamamlanma geçmişi eksik olduğu için hariç tutuldu.',
      definition:
        'İşin oluşturulmasından tamamlandı sayılan bir duruma ilk geçişine kadar ölçülür. Sonradan yeniden açmalar değeri değiştirmez.',
    },
    dataTable: {
      show: 'Veri tablosunu görüntüle',
    },
    insufficientData: {
      no_items: 'Bu kapsamda henüz iş yok.',
      no_active_items: 'Bu kapsamda bitmemiş iş yok.',
      no_completed_items: 'Seçilen tarih aralığında ilk kez tamamlanan iş kaydı yok.',
      few_completed_items:
        'Bu aralıkta yalnızca birkaç iş tamamlandı. Yüzdelik dilimleri yaklaşık gösterge olarak değerlendirin.',
    },
  },
};
