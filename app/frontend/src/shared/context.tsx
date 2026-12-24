// The screens reach the Go side only through here, so a test or a scene can
// stand in for it.
import { createContext, useContext } from 'react';
import { call as real } from '../api';

export type Call = typeof real;
export const CallContext = createContext<Call>(real);
export const useCall = () => useContext(CallContext);
