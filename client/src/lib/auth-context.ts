import { createContext } from "react";

export interface User {
  email: string;
  username: string;
}

export interface AuthContextValue {
  user: User | null;
  loading: boolean;
  refetch: () => Promise<unknown>;
  signOut: () => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | null>(null);
