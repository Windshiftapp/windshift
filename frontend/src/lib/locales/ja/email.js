export default {
  email: {
    footer: {
      automated: 'これは自動送信のメールです。返信しないでください。',
      repliable: 'このメールは、お客様がお問い合わせ中のリクエストがあるためお送りしています。',
    },
    common: {
      greeting: '{name}様',
      openInWindshift: 'Windshift で表示',
      manualLinkHint:
        'ボタンが機能しない場合は、この URL をコピーしてブラウザーに貼り付けてください。',
    },
    duration: {
      minute: '{count}分',
      minutes: '{count}分',
      hour: '{count}時間',
      hours: '{count}時間',
      day: '{count}日',
      days: '{count}日',
    },
    magicLink: {
      subject: 'ポータルにサインイン',
      heading: 'ポータルにサインイン',
      body: '下のボタンをクリックしてサインインしてください。このリンクの有効期間は{expires}です。',
      button: 'サインイン',
      note: 'このリンクをリクエストしていない場合は、このメールを無視してください。リンクがなければ誰もサインインできません。',
    },
    verification: {
      subject: 'メールアドレスの確認',
      heading: 'メールアドレスの確認',
      body: 'アカウントの設定を完了するには、メールアドレスを確認してください。',
      button: 'メールアドレスを確認',
      note: 'このリンクの有効期限は{expires}です。Windshift のアカウントを作成していない場合は、このメールを無視してください。',
    },
    invitation: {
      subject: 'Windshift に招待されました',
      heading: 'Windshift に招待されました',
      body: 'パスワードを設定してアカウントを有効化し、チームでの共同作業を始めましょう。',
      button: 'パスワードを設定',
      note: 'この招待の有効期限は{expires}です。心当たりがない場合は、このメールを無視してください。',
    },
    notificationBatch: {
      subjectOne: 'Windshift — 新しい通知が1件あります',
      subjectOther: 'Windshift — 新しい通知が{count}件あります',
      headingOne: '新しい通知1件',
      headingOther: '新しい通知{count}件',
      intro: '{name}様、新着情報です。',
      manage: 'これらのメールを受け取る頻度は、通知設定で管理できます。',
    },
    mention: {
      subject: '{actor}さんが{itemKey}であなたをメンションしました',
      body: '{actor}さんが{itemKey} · {itemTitle}の{source}であなたをメンションしました',
      source: {
        comment: 'コメント',
        description: '説明',
        item: 'アイテム',
      },
    },
    portalReply: {
      subject: 'Re: {subject}',
      body: '{author}さんが{itemKey} · {itemTitle}に返信しました',
      portalLink: 'ポータルでこのリクエストを表示',
      note: 'やり取りを続けるには、このメールに返信してください。',
    },
    approval: {
      subject: '承認のリクエスト：{itemKey} — {itemTitle}',
      heading: '承認のリクエスト',
      body: '{itemKey} · {itemTitle}についてあなたの承認が必要です。',
      body2:
        '下のボタンをクリックして内容を確認し、判断してください。このリンクの有効期間は{expires}です。',
      button: '承認を確認',
      note: 'このリクエストに心当たりがない場合は、このメールを無視してください。',
    },
    intake: {
      subject: '送信内容を受け付けました（{itemKey}）',
      heading: '送信内容を受け付けました',
      body: 'お問い合わせありがとうございます。ご依頼を{itemKey} · {itemTitle}として登録しました。',
      body2: '担当チームが内容を確認し、できるだけ早くご連絡します。',
      body3: '進捗の確認や詳細の追加は、ポータルから行えます。',
      button: 'リクエストを表示',
      note: '追加の情報がある場合は、このメールに返信してください。',
    },
  },
  notification: {
    dueReminder: {
      title: 'リマインダー：{itemKey}の期限が近づいています',
      message: '{itemTitle}の期限日は{dueDate}です',
    },
    mention: {
      title: 'メンションされました',
      comment: '{actor}さんが{itemTitle}（{itemKey}）のコメントであなたをメンションしました',
      description: '{actor}さんが{itemTitle}（{itemKey}）の説明であなたをメンションしました',
      item: '{actor}さんが{itemTitle}（{itemKey}）であなたをメンションしました',
    },
    approvalStarted: {
      title: '承認が必要です',
      message: '{itemKey}についてあなたの承認が必要です：{itemTitle}',
    },
    approvalEscalated: {
      title: '承認があなたにエスカレーションされました',
      message: '{itemKey}の承認があなたにエスカレーションされました：{itemTitle}',
    },
    incident: {
      title: 'インシデント：{itemTitle}',
      message: '{itemKey}が発生し、確認応答が必要です',
    },
  },
};
