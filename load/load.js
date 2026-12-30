import http from 'k6/http';

const url = __ENV.URL || 'http://localhost:8090';

export const options = {
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: { 'http_req_duration{name:orders}': ['p(99)<500'] },
  scenarios: {
    shop: {
      executor: 'ramping-arrival-rate',
      startRate: 10, timeUnit: '1s',
      preAllocatedVUs: 50, maxVUs: 300,
      stages: [
        { target: 25, duration: '30s' },
        { target: 25, duration: '60s' },
        { target: 45, duration: '30s' },
        { target: 45, duration: '120s' },
      ],
    },
  },
};

export default function () {
  if (Math.random() < 0.5) {
    http.get(`${url}/products/${1 + Math.floor(Math.random() * 1000)}`, { tags: { name: 'products' } });
    return;
  }
  // most requests come from a few busy customers, so Redis answers them
  const busy = Math.random() < 0.9;
  const id = busy ? 1 + Math.floor(Math.random() * 5) : Math.floor(Math.random() * 100000);
  http.get(`${url}/customers/${id}/orders`, { tags: { name: 'orders' } });
}
