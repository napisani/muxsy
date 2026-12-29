# Facets filter and group every list

Sessions and agents are sorted into lists by several unrelated facts: host,
repository, category, attention state, agent kind and labels. Each of them is a
facet, a key with values that a row has none, one or several of. Filtering,
grouping and the category tabs are all uses of facets, so a new one needs no new
controls.

The daemon derives each row's facets from its facts and defines the built-in
ones: their titles, value order and what an empty value means. A new facet is
written once, in `internal/facets`, and reaches the picker, the web page, the
CLI and MCP. A key that no definition names is a label. Sessions carry labels a
person or agent edits; agents carry the labels they were spawned with. A label
may not take a built-in facet's key.

Clients filter, count and group. A session row has its agents' values beside its
own, and an agent has its session's. Values of one facet are alternatives and
different facets must all match. A row with two values of the grouping facet is
listed under both. The category tabs stay, as a quick filter on one facet, and the
inbox's attention sections, below the agents a person pinned, are its rows grouped by state: both read the facet's
definition for their names and order. The
rules are written twice, in `internal/ui/present` and `web/model`, and one
fixture holds them together.

Rejected:
- Each client deriving facets: every new one would be written twice, and the CLI
  and agents would have none.
- One group per combination of values: groups multiply and most hold one row.
