export default {
  workspaceMembers: {
    roles: {
      viewer: {
        name: '閲覧者',
        description: 'ワークスペースの内容を閲覧し、ディスカッションに参加できます',
      },
      editor: {
        name: '編集者',
        description: 'このワークスペースでワークアイテムを作成・編集できます',
      },
      tester: {
        name: 'テスター',
        description: 'アイテムの閲覧、テストの実行、テストケースの管理、不具合の作成ができます',
      },
      administrator: {
        name: '管理者',
        description: 'アクセス権限を含め、ワークスペース全体を管理できます',
      },
    },
  },
};
