export interface HeaderEntry {
  name: string;
  value: string;
}

export interface EchoResponse {
  ok: boolean;
  ip: string;
  ip_family: 'IPv4' | 'IPv6';
  client_port: string;
  ptr: string[];
  ptr_status: string;
  ptr_duration_ms: number;
  http_proto: string;
  tls_version: string;
  tls_cipher: string;
  user_agent: string;
  headers: HeaderEntry[];
  server_time_utc: string;
}

export type DNSRecordType = 'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT' | 'NS';
export type DNSResolverChoice = 'system' | '1.1.1.1' | '8.8.8.8';

export interface DNSRequest {
  domain: string;
  type: DNSRecordType;
  resolver: DNSResolverChoice;
}

export interface DNSRecord {
  type: string;
  value: string;
  priority?: number;
}

export interface DNSResponse {
  ok: boolean;
  domain: string;
  record_type: string;
  resolver: string;
  resolver_label: string;
  status: string;
  records: DNSRecord[];
  duration_ms: number;
}

export type AllowedTLSPort = 443 | 8443 | 465 | 993 | 853;

export interface TLSCheckRequest {
  host: string;
  port: AllowedTLSPort;
}

export interface CertChainNode {
  subject: string;
  issuer: string;
  not_before: string;
  not_after: string;
  is_ca: boolean;
  fingerprint_sha256: string;
}

export interface TLSCheckResponse {
  ok: boolean;
  host: string;
  port: number;
  remote_addr: string;
  verified: boolean;
  verify_note?: string;
  tls_version: string;
  cipher_suite: string;
  alpn: string;
  subject: string;
  subject_cn: string;
  issuer: string;
  issuer_cn: string;
  issuer_org: string;
  sans: string[];
  total_sans: number;
  not_before: string;
  not_after: string;
  days_remaining: number;
  fingerprint_sha256: string;
  chain: CertChainNode[];
  duration_ms: number;
}

export interface PingResponse {
  ts: number;
}

interface APIErrorEnvelope {
  ok?: boolean;
  error?: {
    code?: string;
    message?: string;
  };
}

export class DiagnosticAPIError extends Error {
  public readonly status: number;
  public readonly code: string;

  public constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'DiagnosticAPIError';
    this.status = status;
    this.code = code;
  }
}

async function parseResponse<T>(res: Response): Promise<T> {
  if (res.ok) {
    return (await res.json()) as T;
  }

  let code = `HTTP_${res.status}`;
  let message = `请求失败 (HTTP ${res.status})`;

  try {
    const body = (await res.json()) as APIErrorEnvelope;
    if (body.error?.code) {
      code = body.error.code;
    }
    if (body.error?.message) {
      message = body.error.message;
    }
  } catch {
    // Non-JSON upstream error fallback
  }

  if (res.status === 429) {
    const retryAfter = res.headers.get('Retry-After');
    if (retryAfter) {
      message = `${message}（建议等待 ${retryAfter}s 后重试）`;
    }
  }

  throw new DiagnosticAPIError(res.status, code, message);
}

export async function fetchEcho(signal?: AbortSignal): Promise<EchoResponse> {
  const res = await fetch('/api/v1/echo', {
    method: 'GET',
    cache: 'no-store',
    headers: { Accept: 'application/json' },
    signal,
  });
  return parseResponse<EchoResponse>(res);
}

export async function fetchPingSample(signal?: AbortSignal): Promise<{ rttMs: number; serverTs: number }> {
  const t0 = performance.now();
  const res = await fetch('/api/v1/ping', {
    method: 'GET',
    cache: 'no-store',
    headers: { Accept: 'application/json' },
    signal,
  });
  const data = await parseResponse<PingResponse>(res);
  const rttMs = Math.max(0.05, Math.round((performance.now() - t0) * 100) / 100);
  return { rttMs, serverTs: data.ts };
}

export async function queryDNS(payload: DNSRequest, signal?: AbortSignal): Promise<DNSResponse> {
  const res = await fetch('/api/v1/dns', {
    method: 'POST',
    cache: 'no-store',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
    },
    body: JSON.stringify(payload),
    signal,
  });
  return parseResponse<DNSResponse>(res);
}

export async function queryTLSCheck(payload: TLSCheckRequest, signal?: AbortSignal): Promise<TLSCheckResponse> {
  const res = await fetch('/api/v1/tls-check', {
    method: 'POST',
    cache: 'no-store',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
    },
    body: JSON.stringify(payload),
    signal,
  });
  return parseResponse<TLSCheckResponse>(res);
}
