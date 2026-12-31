import { computed, type MaybeRefOrGetter, toValue } from "vue";
import { usePermissions } from "@/composables/usePermissions";

// Owners and admins may delete shops and environments, change shop
// credentials, manage API keys and packages tokens, and read shop logs. The API enforces
// this; the UI only hides what a member can't use.
export function useCanManageOrganization(
  organizationId: MaybeRefOrGetter<string | null | undefined>,
) {
  return usePermissions(
    computed(() => ({
      organizationId: toValue(organizationId),
      permissions: { organization: ["update"] },
    })),
  );
}
