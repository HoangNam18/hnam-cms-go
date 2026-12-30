# Preview a Joomla export

Use the preview to inspect article names and relationships before migrating
content. This command does not open the SQLite database, publish articles, or
read or download any asset.

```sh
go run ./cmd/cms preview-joomla -file cmd/cms/testdata/joomla-v1.json
```

The input is a normalized Joomla JSON export, not a Joomla database dump.
Prepare a single JSON object (up to 16 MiB) with `"version": 1`, an
`articles` array, and an optional `categories` array. Category records contain
the Joomla `id` and `title`. Article records contain the Joomla `id`, `alias`,
`title`, and `catid`. An optional `images` object holds the Joomla
`image_intro` and `image_fulltext` references. Extract these keys from the
Joomla images field if it is stored as a JSON string.

The report preserves article order and maps each alias to its proposed HNAM
slug without changing it. Check proposed slugs for uniqueness and compatibility
with HNAM before migrating. Each category reference includes its source ID and
the matching name, or `null` when the category was not supplied. Non-blank asset
references are reported as unresolved because the preview does not open them.
