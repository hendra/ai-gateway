import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  integrations: [
    starlight({
      title: 'AI Gateway Docs',
      description: 'Documentation for the self-hostable AI Gateway.',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/ai-gateway/ai-gateway' }],
      sidebar: [
        { label: 'Overview', items: [
          { label: 'Introduction', slug: '' },
          { label: 'Getting Started', slug: 'getting-started' },
          { label: 'Configuration', slug: 'configuration' },
          { label: 'API', slug: 'api' },
          { label: 'Security', slug: 'security' },
          { label: 'Observability', slug: 'observability' },
          { label: 'Deployment', slug: 'deployment' },
        ]},
      ],
    }),
  ],
});
