import { readFileSync, writeFileSync } from 'node:fs';

const notices = ['NOTICE', 'LICENSE', 'swagger-ui-bundle.js.LICENSE.txt'].map((file) =>
  readFileSync(`node_modules/swagger-ui-dist/${file}`, 'utf8').trim()
);
writeFileSync('dist/swagger-licenses.txt', notices.join('\n\n') + '\n');
