// Railway Infrastructure as Code: the public demo, and the test harness's
// real-Plex test server, run service and Ollama. Only the demo and the run
// service have public domains; the rest are reached on Railway's private
// network. There are no pull request environments. Apply changes with
// `railway config plan` then `railway config apply` (see docs/factory.md).
import { defineRailway, github, image, project, service, volume } from 'railway/iac';

export default defineRailway(() => {
	// A real Plex Media Server for the real-Plex checks
	// (docs/testing.md, "Real Plex"). Its claim, identity and database live
	// on this volume: losing it means claiming the server again.
	const plexConfig = volume('plex-test-config', { sizeMB: 1024 });

	// Set on the service, outside this file (IaC does not declare them; the
	// runbook in docs/factory.md lists them):
	// - watch paths `deploy/plex-test/**` only;
	// - PLEX_CLAIM, set by hand for the first start, then removed.
	// It has no domain: the harness reaches it at
	// plex-test.railway.internal:32400, and Mithrandir through the
	// connections plex.tv lists for it.
	const plex = service('plex-test', {
		source: github('SilmarilSoftware/mithrandir'),
		// The image's own entrypoint starts Plex, so there is no start command.
		healthcheck: '/identity',
		env: {
			RAILWAY_DOCKERFILE_PATH: 'deploy/plex-test/Dockerfile',
			PORT: '32400',
			TZ: 'UTC'
		},
		volumeMounts: { '/config': plexConfig },
		// Plex's database is SQLite: never more than one replica.
		replicas: 1
	});

	// The test harness's run service (docs/testing.md, "Test harness"). It
	// shares plex-test's environment, because Railway's private network is per
	// environment. The only service with a public address. Set on the
	// service, outside this file: watch paths `deploy/harness/**` and
	// `cmd/mithrandirtest/**`; a generated `*.up.railway.app` domain on port
	// 8080, keyed by HARNESS_KEY; and the secrets
	// HARNESS_KEY, PLEX_TEST_OWNER_TOKEN and PLEX_TEST_SHARED_TOKEN (without
	// the last, the health check skips the shared-account checks).
	const harness = service('mithrandirtest', {
		source: github('SilmarilSoftware/mithrandir'),
		healthcheck: '/healthz',
		env: {
			RAILWAY_DOCKERFILE_PATH: 'deploy/harness/Dockerfile',
			PORT: '8080',
			// Private addresses, as literals rather than references to the
			// other services, so nothing pulls copies of them along.
			PLEX_TEST_URL: 'http://plex-test.railway.internal:32400',
			PLEX_TEST_SERVER: 'mithrandir-test',
			OLLAMA_URL: 'http://ollama-test.railway.internal:11434'
		},
		// Suites share one Plex server and run one at a time.
		replicas: 1
	});

	// The model suite's Ollama (docs/testing.md, "Test harness"). Private
	// only: no domain, reached by the harness at ollama-test.railway.internal.
	// The suite pulls the models it needs onto the volume. Set on the service,
	// outside this file: sleep when idle (serverless), so it costs nothing
	// between runs and wakes on the harness's first request; limits 8 vCPU and
	// 8 GB (at 4 GB a small model crawled). Railway judges it idle by the
	// packets it sends out, not the requests it answers, so a suite keeps it
	// awake with a pull each minute (start_ticker in scripts/harness-suite.sh).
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

	// The public no-login demo (`--public-demo`): the fakes in-process, a
	// fresh temporary database every hour, so no volume. It follows main.
	// Set on the service, outside this file: a public domain on port 8080,
	// and MITHRANDIR_SERVER_TRUSTED_PROXIES naming Railway's edge, so the
	// rate limits count each visitor.
	const demo = service('mithrandir-demo', {
		source: github('SilmarilSoftware/mithrandir'),
		healthcheck: '/healthz',
		env: {
			PORT: '8080',
			MITHRANDIR_PUBLIC_DEMO: 'true'
		},
		// Each replica would be its own demo, with its own sessions.
		replicas: 1
	});

	return project('mithrandir', {
		resources: [plexConfig, plex, harness, ollamaModels, ollama, demo]
	});
});
