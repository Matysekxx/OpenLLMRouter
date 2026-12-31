export type CatalogPrice = 'verified_free' | 'freemium' | 'trial' | 'paid' | 'unknown';

export interface CatalogAccount {
  keyId: number;
  endpointId: string;
  enabled: number;
  status: string;
  attemptedMs: number | null;
  syncedMs: number | null;
  error: string | null;
  models: number;
}

export interface CatalogProvider {
  platform: string;
  name: string;
  listing: boolean;
  keys: CatalogAccount[];
}

export interface CatalogListing {
  platform: string;
  keyId: number | null;
  modelId: string;
  checkpoint: string;
  kind: string;
  pricing: CatalogPrice;
  reason: string | null;
  contextWindow: number | null;
  vision: number | null;
  tools: number | null;
  lastSeenMs: number | null;
}

export interface CatalogInventoryPage {
  providers: CatalogProvider[];
  models: CatalogListing[];
  total: number;
}
