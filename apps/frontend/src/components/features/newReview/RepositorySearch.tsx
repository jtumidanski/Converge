import { CommandInput } from "@/components/ui/command";
import { repositorySearchPlaceholder } from "@/lib/strings";
import type { Provider } from "@/types/models/provider";

interface RepositorySearchProps {
  provider: Provider | undefined;
  value: string;
  onChange: (value: string) => void;
  onEnter: () => void;
}

/**
 * RepositorySearch is the Command's own input, so arrow keys and Enter reach
 * the results list through cmdk's roving focus rather than a hand-rolled
 * listbox. onEnter only fires when cmdk did not already consume the key.
 */
export function RepositorySearch({ provider, value, onChange, onEnter }: RepositorySearchProps) {
  return (
    <CommandInput
      placeholder={repositorySearchPlaceholder(
        provider?.attributes.kind,
        provider?.attributes.baseUrl,
      )}
      value={value}
      onValueChange={onChange}
      onKeyDown={(event) => {
        if (event.key === "Enter" && !event.defaultPrevented) onEnter();
      }}
    />
  );
}
