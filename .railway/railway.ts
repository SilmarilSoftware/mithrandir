// Railway Infrastructure as Code for the demo-mode previews, the real-Plex
// test server, the test harness's run service and its Ollama. Apply changes with `railway config plan` then
// `railway config apply` (see docs/factory.md).
import { defineRailway, github, image, project, service, volume } from 'railway/iac';

export default defineRailway(() => {
	// Railway builds the repository's root Dockerfile, which it finds on its own.
	const app = service('mithrandir', {
		source: github('SilmarilSoftware/mithrandir'),
		// Replaces the image's entrypoint. Demo mode runs against the built-in
		// fakes, so the service needs no variables, secrets or volume.
		start: '/usr/local/bin/mithrandir --demo',
		healthcheck: '/readyz',
		// Pin the port so the generated domain always targets 8080.
		env: { PORT: '8080' },
		// One SQLite file per instance: never more than one replica.
		replicas: 1
	});

	// A real Plex Media Server for the real-Plex checks
	// (docs/testing.md, "Real Plex"). Its claim, identity and database live
	// on this volume: losing it means claiming the server again.
	const plexConfig = volume('plex-test-config', { sizeMB: 1024 });

	// Set on the service, outside this file (IaC does not declare them; the
	// runbook in docs/factory.md lists them):
	// - watch paths `deploy/plex-test/**` only, so Focused PR Environments
	//   skip this service on pull requests that do not touch it;
	// - a generated `*.up.railway.app` domain on port 32400;
	// - PLEX_CLAIM, set by hand for the first start, then removed.
	const plex = service('plex-test', {
		source: github('SilmarilSoftware/mithrandir'),
		// The image's own entrypoint starts Plex, so there is no start command.
		healthcheck: '/identity',
		env: {
			RAILWAY_DOCKERFILE_PATH: 'deploy/plex-test/Dockerfile',
			PORT: '32400',
			// Railway's edge serves the domain with TLS on 443 and forwards plain
			// HTTP to 32400. Plex publishes this URL to plex.tv as a remote
			// connection, the only one reachable from outside Railway.
			ADVERTISE_IP: 'https://${{RAILWAY_PUBLIC_DOMAIN}}:443',
			TZ: 'UTC'
		},
		volumeMounts: { '/config': plexConfig },
		// Plex's database is SQLite: never more than one replica.
		replicas: 1
	});

	// The test harness's run service (docs/testing.md, "Test harness"). It
	// shares plex-test's environment, because Railway's private network is per
	// environment. Set on the service, outside this file: watch paths
	// `deploy/harness/**` and `cmd/mithrandirtest/**`, so previews skip it; a
	// generated `*.up.railway.app` domain on port 8080; and the secrets
	// HARNESS_KEY, PLEX_TEST_OWNER_TOKEN and PLEX_TEST_SHARED_TOKEN (without
	// the last, the health check skips the shared-account checks).
	const harness = service('mithrandirtest', {
		source: github('SilmarilSoftware/mithrandir'),
		healthcheck: '/healthz',
		env: {
			RAILWAY_DOCKERFILE_PATH: 'deploy/harness/Dockerfile',
			PORT: '8080',
			// A literal, not a reference to plex-test: a reference makes every
			// preview that deploys this service deploy a copy of plex-test too.
			PLEX_TEST_URL: 'https://plex-test-production.up.railway.app',
			PLEX_TEST_SERVER: 'mithrandir-test',
			// Private addresses, as literals for the same reason. The model
			// suite reaches Ollama only here.
			OLLAMA_URL: 'http://ollama-test.railway.internal:11434',
			PLEX_TEST_PRIVATE_URL: 'http://plex-test.railway.internal:32400'
		},
		// Suites share one Plex server and run one at a time.
		replicas: 1
	});

	// The model suite's Ollama (docs/testing.md, "Test harness"). Private
	// only: no domain, reached by the harness at ollama-test.railway.internal.
	// The suite pulls the models it needs onto the volume. Set on the service,
	// outside this file: sleep when idle (serverless), so it costs nothing
	// between runs and wakes on the harness's first request; limits 8 vCPU and
	// 8 GB (at 4 GB a small model crawled).
	const ollamaModels = volume('ollama-test-models', { sizeMB: 5000 });
	const ollama = service('ollama-test', {
		source: image('ollama/ollama:0.40.22'),
		env: {
			// Listen on IPv6 too: Railway's private network is IPv6.
			OLLAMA_HOST: '[::]:11434',
			OLLAMA_KEEP_ALIVE: '10m'
		},
		volumeMounts: { '/root/.ollama': ollamaModels },
		replicas: 1
	});

	return project('mithrandir', { resources: [app, plexConfig, plex, harness, ollamaModels, ollama] });
});
