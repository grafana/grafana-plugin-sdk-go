import SwaggerUI from 'swagger-ui-dist/swagger-ui-bundle.js';
import 'swagger-ui-dist/swagger-ui.css';
import './swagger.css';
import { getManifest, getResources } from './api';
import { pathChoices, savedInstances } from './savedResources';

// Supply choices to Swagger's own select without changing the published OpenAPI schema.
function savedParameters(api, resources) {
  return ({ React, Im }) => ({
    wrapComponents: {
      parameterRow: (Original) => function SavedParameter(props) {
        const { param, rawParam, pathMethod, specSelectors, onChange, isExecute } = props;
        const field = rawParam.get('name');
        const namespace = specSelectors.parameterWithMeta(pathMethod, 'namespace', 'path').get('value');
        const choices = rawParam.get('in') === 'path'
          ? pathChoices(api, resources, pathMethod[0], field, namespace)
          : [];
        const value = param.get('value');
        const fallback = choices.includes(value) ? undefined : choices[0];
        React.useEffect(() => {
          if (isExecute && fallback) onChange(rawParam, fallback);
        }, [isExecute, fallback, rawParam, onChange]);

        if (!choices.length) return React.createElement(Original, props);
        return React.createElement(Original, {
          ...props,
          param: param.setIn(['schema', 'enum'], Im.List(choices)),
        });
      },
    },
  });
}

// Keep the selection local to one operation and namespace. Only the dev server
// sees the variant suffix, which it removes before calling the plugin.
function instancePicker(api, resources) {
  const selected = new Map();
  const key = (method, path, namespace) => `${method} ${path} ${namespace}`;
  return ({ React }) => ({
    wrapComponents: {
      parameterRow: (Original) => (props) => {
        const row = React.createElement(Original, props);
        const { param, pathMethod, isExecute } = props;
        if (param.get('in') !== 'path' || param.get('name') !== 'namespace') return row;
        const [path, method] = pathMethod;
        const namespace = param.get('value');
        const names = savedInstances(api, resources, path, namespace);
        if (!names.length) return row;

        const id = key(method, path, namespace);
        const picker = React.createElement('select', {
          key: id,
          'aria-label': 'Saved instance',
          disabled: !isExecute,
          defaultValue: selected.get(id) ?? names[0],
          onChange: (event) => selected.set(id, event.target.value),
        }, names.map((name) => React.createElement('option', { key: name }, name)));
        return React.createElement(React.Fragment, null, row,
          React.createElement('tr', null,
            React.createElement('td', { className: 'parameters-col_name' }, 'Saved instance'),
            React.createElement('td', { className: 'parameters-col_description' }, picker)
          )
        );
      },
    },
    statePlugins: {
      spec: {
        wrapActions: {
          executeRequest: (execute) => (request) => {
            const { pathName, method, fetch } = request;
            const namespace = request.parameters['path.namespace'];
            const names = savedInstances(api, resources, pathName, namespace);
            const name = selected.get(key(method, pathName, namespace)) ?? names[0];
            if (!name || name === 'instance') return execute(request);
            return execute({
              ...request,
              fetch: (req) => fetch({
                ...req,
                url: req.url.replace('/app/instance', `/app/${encodeURIComponent(name)}`),
              }),
            });
          },
        },
      },
    },
  });
}

function unsupportedKindOperations({ React }) {
  return {
    wrapComponents: {
      OperationSummary: (Original) => (props) => {
        const summary = React.createElement(Original, props);
        if (!props.isShown) return summary;
        const { op, path } = props.operationProps.toObject();
        const action = op.get('x-kubernetes-action');
        const write = ['post', 'put', 'delete', 'deletecollection', 'patch'].includes(action)
          && !path.endsWith('/{name}/status');
        // Check the generated tags too, since a custom route can end in /search or /list-keys.
        const tags = op.get('tags');
        const keys = tags?.includes('Keys') && path.endsWith('/list-keys');
        const search = tags?.includes('Search') && (path.endsWith('/search') || path.endsWith('/search/hybrid'));
        if (!write && !keys && !search) return summary;
        const banner = React.createElement(
          'div',
          { className: 'unsupported-method', role: 'note' },
          'This operation is not supported by the test UI. Use Grafana to run it.'
        );
        return React.createElement(React.Fragment, null, summary, banner);
      },
    },
  };
}

// Link the response to its own trace, even when several operations are open.
function responseTrace({ React }) {
  return {
    wrapComponents: {
      liveResponse: (Original) => (props) => {
        const trace = props.response.getIn(['headers', 'trace-id']);
        const response = React.createElement(Original, props);
        if (!trace) return response;
        const link = React.createElement('a', {
          className: 'response-trace',
          href: `/?tab=traces&trace=${encodeURIComponent(trace)}`,
          target: '_blank',
          rel: 'noopener noreferrer',
        }, 'View trace ↗');
        return React.createElement(React.Fragment, null, link, response);
      },
    },
  };
}

async function showDocs() {
  const manifest = await getManifest();
  const versions = manifest.apis.filter((api) => api.served);
  const picker = document.querySelector('header select');
  picker.replaceChildren();
  if (!versions.length) {
    picker.add(new Option(manifest.exists ? 'No served APIs' : 'No manifest found'));
    return;
  }

  const requested = new URLSearchParams(location.search).get('api');
  for (const { group, version } of versions) {
    const name = `${group}/${version}`;
    picker.add(new Option(name, name, false, name === requested));
  }
  picker.disabled = false;
  picker.onchange = () => {
    location.assign(`/swagger/?api=${encodeURIComponent(picker.value)}`);
  };

  const api = versions[picker.selectedIndex];
  const { group, version } = api;
  const { resources } = await getResources().catch(() => ({ resources: [] }));
  document.title = `${group}/${version} · Swagger UI`;
  SwaggerUI({
    dom_id: '#swagger-ui',
    url: `/api/openapi/${encodeURIComponent(group)}/${encodeURIComponent(version)}`,
    plugins: [savedParameters(api, resources), instancePicker(api, resources), unsupportedKindOperations, responseTrace],
    deepLinking: true,
    displayOperationId: true,
    tryItOutEnabled: true,
    validatorUrl: null,
  });
}

showDocs().catch((error) => {
  document.querySelector('header select').replaceChildren(new Option('Unavailable'));
  document.querySelector('#swagger-ui').textContent = error.message;
});
