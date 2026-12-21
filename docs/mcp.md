# Use Mithrandir from your own agent

Mithrandir serves its library tools over the Model Context Protocol (MCP),
so an AI agent you already use, such as Claude Code, Cursor, VS Code or
Codex, can search your libraries and send collections and playlists to
Review. It works as you, with what Plex lets you see.

An agent never changes Plex. What it proposes waits in **Review**, where you
add it to Plex or reject it, as with anything Mithrandir suggests.

## Make a token

1. Open **Settings › Agents**.
2. Give the token a name that says where it is used, such as
   `Claude Code on my laptop`, and select **Make token**.
3. Copy the token now. Mithrandir keeps only a hash of it, so it is shown
   only once. Make a new one if you lose it.

The page also shows the address agents connect to: your Mithrandir address
followed by `/mcp`, such as `http://mithrandir.lan:8080/mcp`.

Make one token for each agent or computer. **Remove** a token to cut its
agent off at once; proposals it sent stay in Review. A token stops working
when you are removed from Mithrandir, and until you sign in again if Plex
signs you out.

Treat a token like a password. Anyone who has it can read your libraries
and send proposals as you. On plain HTTP at home, the token crosses your
network unencrypted, like the rest of Mithrandir's traffic
([Plain HTTP at home](install.md#plain-http-at-home)).

## Connect an agent

In the examples, replace the address with yours and `mth_…` with your token.

### Claude Code

Run this in a terminal. Settings › Agents shows it with your address and
token filled in.

```sh
claude mcp add --transport http mithrandir http://mithrandir.lan:8080/mcp \
  --header "Authorization: Bearer mth_…"
```

Add `--scope user` to use it in every project.

### Cursor

Add Mithrandir as a remote MCP server in Cursor's MCP settings, or in
`~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "mithrandir": {
      "url": "http://mithrandir.lan:8080/mcp",
      "headers": { "Authorization": "Bearer mth_…" }
    }
  }
}
```

### VS Code

In `.vscode/mcp.json`, VS Code can ask for the token once and keep it in its
secret storage:

```json
{
  "inputs": [
    { "type": "promptString", "id": "mithrandir-token", "description": "Mithrandir agent token", "password": true }
  ],
  "servers": {
    "mithrandir": {
      "type": "http",
      "url": "http://mithrandir.lan:8080/mcp",
      "headers": { "Authorization": "Bearer ${input:mithrandir-token}" }
    }
  }
}
```

### Codex

In `~/.codex/config.toml`, with the token in the `MITHRANDIR_TOKEN`
environment variable:

```toml
[mcp_servers.mithrandir]
url = "http://mithrandir.lan:8080/mcp"
bearer_token_env_var = "MITHRANDIR_TOKEN"
```

### Claude Desktop and claude.ai

Their custom connectors connect from Anthropic's cloud, so they need
Mithrandir at a public HTTPS address and sign-in with OAuth, which Mithrandir
does not offer yet. Claude Desktop can still reach Mithrandir on your
network through the `mcp-remote` bridge, which needs Node.js. In
`claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "mithrandir": {
      "command": "npx",
      "args": ["mcp-remote", "http://mithrandir.lan:8080/mcp", "--allow-http", "--header", "Authorization:${MITHRANDIR_AUTH}"],
      "env": { "MITHRANDIR_AUTH": "Bearer mth_…" }
    }
  }
}
```

Leave out `--allow-http` for an `https://` address.

## What an agent can do

Start by asking it about your libraries, such as "Which of my movies would
make a good heist collection?". It uses these tools:

| Tool | What it does |
| --- | --- |
| `list_libraries` | Your libraries that Mithrandir reads, with whether you own the server |
| `search_library` | Finds items by meaning, such as a theme or mood |
| `similar_items` | Finds items like one it found |
| `filter_library` | Lists items by actor, director, genre, studio, label, collection, year or runtime |
| `inspect_items` | Reads items' details |
| `suggest_candidates` | Suggests series, directors, studios and labels that would make good collections |
| `list_collections` | The collections Mithrandir manages, for the server's owner |
| `propose` | Sends a new collection or playlist to Review |
| `propose_addition` | Sends adding items to a collection to Review, for the server's owner |

Only the owner of a Plex server can have collections there. On a server
shared with you, an agent proposes playlists, which are yours alone.

Items come back numbered, and an agent passes those numbers to the next
tool. A token keeps its numbers, so a number means the same item next time
too.

## When something goes wrong

- **401**: the token is wrong, removed, or you need to sign in to
  Mithrandir again.
- **403**: the request came from a web page on another site. Agents send no
  such header, so check that nothing in between adds one.
- A tool says Mithrandir **could not check your access with Plex**: plex.tv
  did not answer; try again later.
- A tool says a library is **turned off**: an admin can turn it on in
  **Settings › Libraries**.
