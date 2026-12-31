# Database Migrations

Schema changes belong in migration files under `src/db/migrations/`.
Create them with:

```sh
npm run db:migration:create --name=add_embedding_index
```

Startup (`initDb()`) applies pending migrations automatically unless
`NODE_ENV=development`. This includes production, tests and `npm run dev`,
which does not set `NODE_ENV`. With `NODE_ENV=development`, startup applies
nothing and exits if the database was never migrated; run pending migrations
manually with:

```sh
npm run db:migration:up
```

Use `db:migration:fresh` only for local development or tests. It drops app
tables, then runs all migrations so the DB is immediately usable:

```sh
npm run db:migration:fresh
```

Never run `db:migration:fresh` in production.

The legacy baseline seeds historical model rows with `source = 'catalog'`.
Keep these migrations intact for existing databases. New models come from
provider discovery or local configuration. Change provider discovery rules
in the server instead of adding a migration for each model update.

Use `db:migration:status` to inspect which migration files have already run.
