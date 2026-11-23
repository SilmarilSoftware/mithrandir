// Railway Infrastructure as Code for the demo-mode previews. Apply changes
// with `railway config plan` then `railway config apply` (see docs/factory.md).
// Railway builds the repository's Dockerfile, which it finds on its own.
import { defineRailway, github, project, service } from 'railway/iac';

export default defineRailway(() => {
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

	return project('mithrandir', { resources: [app] });
});
