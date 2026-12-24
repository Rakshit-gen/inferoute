// Requests answered per second by each backend, sampled once a second from the
// gateway's /metrics (inferoute_requests_total, status 200). Measured on a laptop:
// 3 mock backends behind least_latency, vllm-a and vllm-b at 40 ms, vllm-c at
// 160 ms, 12 closed-loop clients. vllm-b was killed at about 12 s and started
// again at about 24 s; the health check runs every second, and it was back in
// rotation by 26 s.
export const FAILOVER_RUN = [
  { key: 's1', label: '1 s', values: { 'vllm-a': 134, 'vllm-b': 116, 'vllm-c': 7 } },
  { key: 's2', label: '2 s', values: { 'vllm-a': 128, 'vllm-b': 126, 'vllm-c': 6 } },
  { key: 's3', label: '3 s', values: { 'vllm-a': 124, 'vllm-b': 131, 'vllm-c': 6 } },
  { key: 's4', label: '4 s', values: { 'vllm-a': 130, 'vllm-b': 125, 'vllm-c': 6 } },
  { key: 's5', label: '5 s', values: { 'vllm-a': 126, 'vllm-b': 116, 'vllm-c': 7 } },
  { key: 's6', label: '6 s', axisLabel: '6s', values: { 'vllm-a': 124, 'vllm-b': 131, 'vllm-c': 6 } },
  { key: 's7', label: '7 s', values: { 'vllm-a': 126, 'vllm-b': 123, 'vllm-c': 7 } },
  { key: 's8', label: '8 s', values: { 'vllm-a': 125, 'vllm-b': 128, 'vllm-c': 7 } },
  { key: 's9', label: '9 s', values: { 'vllm-a': 133, 'vllm-b': 118, 'vllm-c': 8 } },
  { key: 's10', label: '10 s', values: { 'vllm-a': 130, 'vllm-b': 118, 'vllm-c': 8 } },
  { key: 's11', label: '11 s', values: { 'vllm-a': 133, 'vllm-b': 120, 'vllm-c': 6 } },
  { key: 's12', label: '12 s', axisLabel: '12s', values: { 'vllm-a': 226, 'vllm-b': 0, 'vllm-c': 11 } },
  { key: 's13', label: '13 s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's14', label: '14 s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's15', label: '15 s', values: { 'vllm-a': 220, 'vllm-b': 0, 'vllm-c': 12 } },
  { key: 's16', label: '16 s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's17', label: '17 s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's18', label: '18 s', axisLabel: '18s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 12 } },
  { key: 's19', label: '19 s', values: { 'vllm-a': 220, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's20', label: '20 s', values: { 'vllm-a': 233, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's21', label: '21 s', values: { 'vllm-a': 240, 'vllm-b': 0, 'vllm-c': 12 } },
  { key: 's22', label: '22 s', values: { 'vllm-a': 222, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's23', label: '23 s', values: { 'vllm-a': 232, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's24', label: '24 s', axisLabel: '24s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 12 } },
  { key: 's25', label: '25 s', values: { 'vllm-a': 230, 'vllm-b': 0, 'vllm-c': 13 } },
  { key: 's26', label: '26 s', values: { 'vllm-a': 193, 'vllm-b': 46, 'vllm-c': 10 } },
  { key: 's27', label: '27 s', values: { 'vllm-a': 121, 'vllm-b': 133, 'vllm-c': 6 } },
  { key: 's28', label: '28 s', values: { 'vllm-a': 123, 'vllm-b': 122, 'vllm-c': 6 } },
  { key: 's29', label: '29 s', values: { 'vllm-a': 128, 'vllm-b': 123, 'vllm-c': 7 } },
  { key: 's30', label: '30 s', axisLabel: '30s', values: { 'vllm-a': 119, 'vllm-b': 134, 'vllm-c': 7 } },
  { key: 's31', label: '31 s', values: { 'vllm-a': 121, 'vllm-b': 123, 'vllm-c': 6 } },
  { key: 's32', label: '32 s', values: { 'vllm-a': 116, 'vllm-b': 134, 'vllm-c': 7 } },
  { key: 's33', label: '33 s', values: { 'vllm-a': 118, 'vllm-b': 136, 'vllm-c': 7 } },
  { key: 's34', label: '34 s', values: { 'vllm-a': 124, 'vllm-b': 128, 'vllm-c': 7 } },
  { key: 's35', label: '35 s', values: { 'vllm-a': 126, 'vllm-b': 124, 'vllm-c': 6 } },
]
