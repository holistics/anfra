# Running anfra on Floo

[Floo](https://getfloo.com) hosts web apps that an agent builds and manages through its MCP server and API, with managed Postgres, sign-in, secrets and logs. Running anfra there means deploying the Docker image from [docker.md](docker.md) as a Floo app, with a fixed copy of your repo in the image, and pointing a data source at Floo's managed Postgres or at a warehouse you already have.

## Prepare the repo

Add a `Dockerfile` at the repo's root that copies the repo onto the anfra image. Pin a version and its digest, as [docker.md](docker.md#build-an-image-with-a-repo-in-it) describes, so a rebuild gets the same anfra:

```dockerfile
FROM ghcr.io/holistics/anfra:<version>@sha256:<digest>
COPY --chown=anfra:anfra . /repo
```

The image already runs `anfra serve` on port 7878 as the `anfra` user (UID 1000). Keep both. Another UID is not supported ([docker.md](docker.md#users)), and the app's port on Floo is 7878.

Keep credentials out of the image. Write `.anfra/data_sources.yml` with environment references only, so the copied file holds no secret:

```yaml
data_sources:
  app:
    type: postgresql
    connection:
      host: ${PG_HOST}
      port: ${PG_PORT|fromjson}
      user: ${PG_USER}
      password: ${PG_PASSWORD}
      dbname: ${PG_DBNAME}
```

`port` needs `|fromjson` because anfra requires a number there, not text ([configs.md](configs.md)). For a warehouse other than Postgres, keep its usual `type` and `connection` keys and reference its credentials the same way.

## Deploy it

Connect your agent to Floo's MCP server, `https://api.getfloo.com/mcp`, with OAuth or an `Authorization: Bearer` header carrying your Floo API key. The [Floo MCP guide](https://getfloo.com/docs/guides/mcp) has the setup for each client. Then ask the agent to deploy the repo, naming the requirements anfra has:

> Deploy this repo on Floo from its Dockerfile. The app listens on port 7878. Provision a managed Postgres database and set `PG_HOST`, `PG_PORT`, `PG_USER`, `PG_PASSWORD` and `PG_DBNAME` as secrets from its connection details. Also set `ANFRA_HIDE_ERROR_CAUSES=1`, and set `ANFRA_SITE_URL` to the app's public URL once you know it. Keep the app private behind Floo sign-in.

Use a read-only Postgres user for `PG_USER` when the database holds data anfra only queries. anfra runs the SQL your models define, and everyone who can reach the app can run those queries, so the database user should hold no more access than the models need.

When the deploy finishes, the app's URL lists the repo's Data Apps, as `http://localhost:7878/` does in [docker.md](docker.md#run-it-on-a-repo). The core API is under `/api` and MCP at `/mcp`.

## Keep it private

`anfra serve` has no authentication ([designs/security.md](../designs/security.md)). Anyone who reaches the app can query the repo's data through its Data Apps, its API and its MCP endpoint. Floo's sign-in is the only gate, so keep the app restricted to the people who may query the data, and check from a signed-out browser that the URL does not load before you share it.

`ANFRA_HIDE_ERROR_CAUSES=1` matters for the same reason. Without it, an error shows its cause to whoever made the request, which can include SQL, database errors and file paths.

## Update it

A deploy serves the repo as it was copied into the image. To publish a change to a model or a Data App, deploy again from the updated repo. To move to a newer anfra, update the pinned version and digest in the `Dockerfile` first, then deploy.

anfra's state in the container, its logs and its compile and query caches, does not survive a redeploy. That costs a cold cache, nothing else. The repo and the database hold everything that matters, and both live outside the container. Floo keeps the app's logs, so `anfra serve` writing its log to stderr ([docker.md](docker.md#logs)) is where you read them after a deploy.
