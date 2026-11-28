import { createContext, type ReactNode, useContext } from "react";
import { useStore } from "zustand";

import type { SoundApi } from "../api/soundApi";
import type { SoundActions, SoundState, SoundStore } from "./store";

// What the components of the Sound Editor share: the store of the document and the client of the API.
interface Value {
	store: SoundStore;
	api: SoundApi;
}

const Context = createContext<Value | null>(null);

export function SoundEditorProvider({
	store,
	api,
	children,
}: {
	store: SoundStore;
	api: SoundApi;
	children: ReactNode;
}): ReactNode {
	return <Context.Provider value={{ store, api }}>{children}</Context.Provider>;
}

function useValue(): Value {
	const v = useContext(Context);
	if (v === null) throw new Error("SoundEditorProvider is missing");
	return v;
}

export function useSound<T>(
	selector: (state: SoundState & SoundActions) => T,
): T {
	return useStore(useValue().store, selector);
}

export function useSoundStore(): SoundStore {
	return useValue().store;
}

export function useSoundApi(): SoundApi {
	return useValue().api;
}
