// Each Go instance gets its own preview. Acquire an RPC stub for each
// operation in the current request context. Never replay a failed write.
export function databaseClient(namespace) {
  const session = crypto.randomUUID();
  let step = null;

  async function read(sql, args, options) {
    const { rows, types } = await namespace.getByName(session).read(sql, args, options);
    if (types) rows.columnTypes = types;
    return rows;
  }

  async function write(sql, args) {
    try {
      const result = await namespace.getByName(session).write(step, sql, args);
      step = result.step;
      if (result.types) result.rows.columnTypes = result.types;
      return { rows: result.rows, meta: result.meta };
    } finally {
      if (sql === 'COMMIT' || sql === 'ROLLBACK') step = null;
    }
  }

  // Preserve the workers-go prepared statement surface and the column
  // metadata used by the Go driver for dates and boolean conversions.
  return {
    DB: {
      prepare(sql) {
        return { bind: (...args) => ({ raw: options => read(sql, args, options) }) };
      },
    },
    WRITER: {
      prepare(sql) {
        return {
          bind: (...args) => ({
            run: () => write(sql, args),
            raw: async () => (await write(sql, args)).rows,
          }),
        };
      },
    },
  };
}
