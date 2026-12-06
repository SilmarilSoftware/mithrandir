# Load test

`make loadtest` measures Mithrandir against very large synthetic Plex
libraries: how long sync, indexing and categorizing take, how much memory and
disk they use, and whether the API stays responsive while they run. It is a
manual step, never part of required CI: a 200,000-film run takes most of an
hour.

```sh
make loadtest                                  # 5,000 films, fake embedder
make loadtest SIZES=5k,50k,200k                # several sizes, one report
make loadtest SIZES=20k+3k                     # 20,000 films and 3,000 TV shows (about 180,000 episodes)
make loadtest SIZES=50k EMBED=builtin          # index with the real builtin model
make loadtest SIZES=200k USERS=2               # then a second user of the same server syncs and indexes
```

The report goes to `bin/loadtest/<time>/report.md`, with the raw numbers in
`report.json` and each run's app log beside them.

## How it works

`internal/loadtest` does everything in one process except the app:

1. `fakeplex.Generate` makes a library of the given size. Films have the
   cast, crew, studios, labels, summaries, collections and playlists a large
   real library has, and people and studios repeat the way they do in one.
   Shows have 1 to 12 seasons of 6 to 24 episodes, about 60 episodes a show,
   and fakeplex serves them with Plex's TV routes (`type=2/3/4` listings,
   `children`, `allLeaves`).
2. fakeplex serves that library and fakellm serves a scripted model on
   loopback ports. fakellm's vectors have the builtin model's 384 dimensions,
   so the database holds what a real index holds.
3. The built binary runs as its own process, outside demo mode, in test mode
   with the fake plex.tv and loopback Plex allowed, so its memory and CPU are
   its own. The test signs in as the server owner, connects the server and
   points the model roles at fakellm.
4. It runs the phases: **sync** (turning the library on), **index** (the
   index job the sync queues), **idle**, **categorize** (one batch),
   **resync** (a sync that finds nothing new, as the nightly schedule runs)
   and **reindex** (which should embed nothing). With `USERS=2` the admin
   then invites a second Plex account the server is shared with, who signs
   in and connects it: **sync (user 2)** and **index (user 2)** are their
   first sync and index, and the report lists the rows and megabytes they
   added to each table. Users of one server share film details and vectors
   (ADR 0037), so that is their own item rows and little else, and their
   index embeds nothing.
5. Throughout, probes call the API on a beat, as a person's browser would:
   the session check, Home, browsing (first page, search, a deep page, a genre
   filter), the categorize and index status, a small write, a new sign-in and
   a chat turn, which runs as a job. The report gives p50, p95 and max per
   phase.
6. After the app stops, it times in-process what categorize and chat do with
   the whole library (read it, build the candidate engine's input, discover
   groups, load and rank every vector, then load them into chat's cache and
   time a warm search), times the categorize summary job and
   the categorize status that reads it, projects a TV sync of every episode
   with the movie sync's store calls, and embeds a sample with the builtin
   model to measure its speed.

`EMBED=fake` (the default) measures the pipeline and the database, not the
model; the builtin sample gives the model's speed and the time the library
would take at it. `EMBED=builtin` indexes with the real model, which takes
about 30 minutes per 50,000 films on 4 vCPU.

The load generator shares the machine with the app, so absolute numbers
depend on the box; compare runs on the same one.
