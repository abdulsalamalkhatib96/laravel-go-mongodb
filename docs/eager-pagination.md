# Eager loading with keyset pagination

Use `EagerLoadObjectIDPage(ctx, repo.Query(), cursor, 50, idExtractor, loaders...)` for a bounded ObjectID page with related models. The extra row used to discover whether another page exists is never passed to loaders. Existing query filters and collection policies are preserved. Loaders run in sequence on the same context; use HasMany/BelongsTo/BelongsToMany rather than querying once per parent.

The next cursor remains tied to the original page order even if loaders attach fields. Loaders should not modify identity fields. Failed loaders return no page; they must be read-only with respect to persistent data. This is not snapshot pagination across requests. Use stable filters and relevant indexes. Run the real MongoDB query-count and pagination regression tests before release.
