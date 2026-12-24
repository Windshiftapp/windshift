/**
 * Transactional and notification email copy.
 *
 * Rendered by the Go backend (internal/i18n) via the `t` template function, so
 * the copy lives beside the UI catalogs and is covered by the same key and
 * placeholder parity checks. Placeholders use {name} syntax.
 */
export default {
  email: {
    footer: {
      automated: 'Bu otomatik bir e-postadır, lütfen yanıtlamayın.',
      repliable: 'Bizde açık bir talebiniz olduğu için bu e-postayı alıyorsunuz.',
    },
    common: {
      greeting: 'Merhaba {name},',
      openInWindshift: "Windshift'te görüntüle",
      manualLinkHint: "Düğme çalışmazsa bu URL'yi kopyalayıp tarayıcınıza yapıştırın:",
    },
    duration: {
      minute: '{count} dakika',
      minutes: '{count} dakika',
      hour: '{count} saat',
      hours: '{count} saat',
      day: '{count} gün',
      days: '{count} gün',
    },
    magicLink: {
      subject: 'Portalınıza giriş yapın',
      heading: 'Portalınıza giriş yapın',
      body: 'Giriş yapmak için aşağıdaki düğmeye tıklayın. Bağlantının geçerlilik süresi: {expires}.',
      button: 'Giriş yap',
      note: 'Bu bağlantıyı siz istemediyseniz e-postayı dikkate almayabilirsiniz; bağlantı olmadan kimse giriş yapamaz.',
    },
    verification: {
      subject: 'E-posta adresinizi doğrulayın',
      heading: 'E-postanızı doğrulayın',
      body: 'Hesabınızın kurulumunu tamamlamak için e-posta adresinizi onaylayın.',
      button: 'E-postayı doğrula',
      note: 'Bu bağlantının geçerlilik süresi: {expires}. Windshift hesabı oluşturmadıysanız bu e-postayı dikkate almayabilirsiniz.',
    },
    invitation: {
      subject: "Windshift'e davet edildiniz",
      heading: "Windshift'e davet edildiniz",
      body: 'Hesabınızı etkinleştirmek ve ekibinizle birlikte çalışmaya başlamak için bir şifre belirleyin.',
      button: 'Şifre belirle',
      note: 'Bu davetin geçerlilik süresi: {expires}. Böyle bir davet beklemiyorsanız e-postayı dikkate almayabilirsiniz.',
    },
    notificationBatch: {
      subjectOne: 'Windshift — 1 yeni bildiriminiz var',
      subjectOther: 'Windshift — {count} yeni bildiriminiz var',
      headingOne: '1 yeni bildirim',
      headingOther: '{count} yeni bildirim',
      intro: 'Merhaba {name}, yenilikler şöyle:',
      manage: 'Bu e-postaları ne sıklıkta alacağınızı bildirim tercihlerinizden ayarlayın.',
    },
    mention: {
      subject: '{actor} sizden bahsetti: {itemKey}',
      body: '{actor} sizden {source} bahsetti: {itemKey} · {itemTitle}',
      source: {
        comment: 'bir yorumda',
        description: 'açıklamada',
        item: 'bir işte',
      },
    },
    portalReply: {
      subject: 'Ynt: {subject}',
      body: '{author} yanıt yazdı: {itemKey} · {itemTitle}',
      portalLink: 'Bu talebi portalınızda görüntüleyin',
      note: 'Yazışmayı sürdürmek için bu e-postayı yanıtlamanız yeterli.',
    },
    approval: {
      subject: 'Onay istendi: {itemKey} — {itemTitle}',
      heading: 'Onay istendi',
      body: 'Şu iş için onayınız gerekiyor: {itemKey} · {itemTitle}.',
      body2: 'İnceleyip karar vermek için aşağıdaki düğmeye tıklayın. Bağlantının geçerlilik süresi: {expires}.',
      button: 'Onay talebini incele',
      note: 'Böyle bir talep beklemiyorsanız bu e-postayı dikkate almayabilirsiniz.',
    },
    intake: {
      subject: 'Talebinizi aldık ({itemKey})',
      heading: 'Talebinizi aldık',
      body: 'Bize ulaştığınız için teşekkür ederiz. Talebiniz şu kayıtla alındı: {itemKey} · {itemTitle}.',
      body2: 'Ekibimiz talebinizi inceleyip en kısa sürede size dönüş yapacak.',
      body3: 'Gelişmeleri portalınızdan takip edebilir ve ayrıntı ekleyebilirsiniz:',
      button: 'Talebi görüntüle',
      note: 'Daha fazla bilgi eklemek için bu e-postayı yanıtlamanız yeterli.',
    },
  },
  notification: {
    dueReminder: {
        title: 'Hatırlatma: {itemKey} için son tarih yaklaşıyor',
        message: '{itemTitle} için son tarih: {dueDate}',
    },
    mention: {
        title: 'Sizden bahsedildi',
        comment: '{actor} bir yorumda sizden bahsetti: {itemTitle} ({itemKey})',
        description: '{actor} açıklamada sizden bahsetti: {itemTitle} ({itemKey})',
        item: '{actor} sizden bahsetti: {itemTitle} ({itemKey})',
    },
    approvalStarted: {
        title: 'Onay gerekiyor',
        message: '{itemKey}: {itemTitle} için onayınız gerekiyor',
    },
    approvalEscalated: {
        title: 'Onay üst kademe olarak size iletildi',
        message: '{itemKey}: {itemTitle} için bir onay üst kademe olarak size iletildi',
    },
    incident: {
        title: 'Olay: {itemTitle}',
        message: '{itemKey} tetiklendi ve üstlenilmesi gerekiyor',
    },
  },
};
