import {
	createContext,
	type ReactNode,
	useContext,
	useEffect,
	useMemo,
} from "react";
import { useStore } from "zustand";

import type { SoundApi } from "../api/soundApi";
import { AudioEngine } from "../audioEngine";
import type { SoundActions, SoundState, SoundStore } from "./store";

// What the components of the Sound Editor share: the store of the document, the client of the API and the engine of
// the transport (the live graph that plays the render, SDD-026 section 5.1).
interface Value {
	store: SoundStore;
	api: SoundApi;
	engine: AudioEngine;
}

const Context = createContext<Value | null>(null);

export function SoundEditorProvider({
	store,
	api,
	engine,
	children,
}: {
	store: SoundStore;
	api: SoundApi;
	engine?: AudioEngine;
	children: ReactNode;
}): ReactNode {
	const own = useMemo(() => engine ?? new AudioEngine(), [engine]);

	useEffect(() => () => own.dispose(), [own]);

	return (
		<Context.Provider value={{ store, api, engine: own }}>
			{children}
		</Context.Provider>
	);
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

export function useAudioEngine(): AudioEngine {
	return useValue().engine;
}
