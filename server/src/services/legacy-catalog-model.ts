// Shape of model defaults cached in databases created before local discovery.
export interface CatalogModel {
  platform: string;
  modelId: string;
  displayName: string;
  intelligenceRank: number;
  speedRank: number;
  sizeLabel: string;
  limits: { rpm: number | null; rpd: number | null; tpm: number | null; tpd: number | null };
  monthlyTokenBudget: string | null;
  contextWindow: number | null;
  enabled: boolean;
  /** Per platform+model. Absent/null = not checked for this row (#2260): the
   *  app then fills it from lib/model-capabilities.ts, true only where the
   *  vendor documents it. An explicit false always stays false. */
  supportsVision?: boolean | null;
  supportsTools?: boolean | null;
  /** 'text' (default/absent) routes to the chat `models` table; 'image'/'audio'
   *  route to the separate `media_models` table. */
  modality?: string;
  /** Short display note for media models (e.g. "Keyless - up to 1024x1024"). */
  mediaNote?: string;
  /** Adapter request flavor for media rows, where one platform hosts more than
   *  one deployment style (cloudflare images: absent/'json' = JSON body,
   *  'multipart' = form-data, which the FLUX.2 family requires). Mirrors the
   *  same field on CatalogTranscriptionModel and lands in meta_json. */
  requestStyle?: string | null;
}
