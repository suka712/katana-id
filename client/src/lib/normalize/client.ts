import { axiosInstance } from "@/lib/axios";
import { mockNormalizeDatetime } from "./mock";
import type { NormalizeRequest, NormalizeResponse } from "./types";

// Sample mode stays on until the API exists. Set VITE_USE_MOCK=false to call the server.
export const USE_MOCK = import.meta.env.VITE_USE_MOCK !== "false";

export const normalize = async <R = unknown>(id: string, req: NormalizeRequest): Promise<NormalizeResponse<R>> => {
  if (USE_MOCK) {
    if (id !== "datetime") throw new Error(`No sample responses for "${id}" yet`);
    return mockNormalizeDatetime(req) as NormalizeResponse<R>;
  }
  const { data } = await axiosInstance.post<NormalizeResponse<R>>(`/v1/normalize/${encodeURIComponent(id)}`, req);
  return data;
};
