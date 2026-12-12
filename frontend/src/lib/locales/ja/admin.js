export default {
  settings: {
    themeManager: {
      defaults: {
        default: {
          name: 'デフォルト',
          description: '標準のナビゲーション色を使ったシンプルなテーマ',
        },
        ocean: {
          name: 'オーシャン',
          description: '青みがかったプロフェッショナルなナビゲーションテーマ',
        },
        forest: { name: 'フォレスト', description: '自然をイメージした緑のナビゲーションテーマ' },
      },
    },
    configSets: {
      defaults: {
        configuration: {
          name: 'デフォルト構成',
          description: '基本のワークフローと画面を含むデフォルトの構成セット',
        },
        notifications: {
          name: 'デフォルトの通知',
          description: 'ワークアイテムの更新に対する標準の通知ルール',
        },
      },
    },
    linkTypes: {
      defaults: {
        tests: { name: 'テスト', description: 'テストケースがワークアイテムをテストします' },
        implements: { name: '実装', description: 'ワークアイテムが別のワークアイテムを実装します' },
        dependsOn: {
          name: '依存',
          description: 'ワークアイテムが別のワークアイテムに依存しています',
        },
        relatesTo: { name: '関連', description: '双方向の一般的な関連です' },
        linksTo: { name: 'リンク', description: '一方向の一般的なリンクです' },
        duplicates: { name: '重複', description: 'ワークアイテムが別のワークアイテムの重複です' },
        childOf: { name: '子', description: '別の階層としての親子関係です' },
        page: { name: 'ページ', description: 'ワークアイテムがナレッジページを参照しています' },
      },
    },
    statusCategories: {
      defaults: {
        toDo: { name: '未着手', description: 'まだ着手していない作業' },
        inProgress: { name: '進行中', description: '現在進めている作業' },
        done: { name: '完了', description: '完了した作業' },
      },
    },
    itemTypes: {
      defaults: {
        initiative: 'イニシアチブ',
        epic: 'エピック',
        story: 'ストーリー',
        task: 'タスク',
        bug: 'バグ',
        subtask: 'サブタスク',
      },
    },
    hierarchyLevels: {
      defaults: {
        initiative: {
          name: 'イニシアチブ',
          description: '複数のエピックにまたがる、高レベルの戦略的な作業',
        },
        epic: {
          name: 'エピック',
          description: 'ストーリーに分解できる大きなワークアイテム',
        },
        story: {
          name: 'ストーリー',
          description: '価値を提供するユーザーストーリーまたは機能',
        },
        task: {
          name: 'タスク',
          description: '個別のワークアイテムまたは技術的なタスク',
        },
        activity: {
          name: 'アクティビティ',
          description: 'タスク内の個別のアクティビティ',
        },
      },
    },
  },
};
