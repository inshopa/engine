package catalog

import (
	"context"
	"strings"

	"inshopa.ir/engine/core/fault"
)

type OptionValue struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type ProductOption struct {
	ID     string        `json:"id"`
	Label  string        `json:"label"`
	Values []OptionValue `json:"values"`
}

type Definition struct {
	newOptions, newValues map[string]bool
	Options               []ProductOption `json:"options"`
}

func (in *Definition) Prepare(next func() string) error {
	if len(in.Options) > 5 {
		return fault.ProductOptionLimit
	}
	// Generate operation identities before entering the retryable transaction.
	// A rolled-back first attempt must not turn a new definition into an update.
	newOptions, newValues := map[string]bool{}, map[string]bool{}
	for i := range in.Options {
		o := &in.Options[i]
		if o.ID == "" {
			o.ID = next()
			newOptions[o.ID] = true
		}
		for j := range o.Values {
			v := &o.Values[j]
			if v.ID == "" {
				v.ID = next()
				newValues[v.ID] = true
			}
		}
	}

	in.newOptions, in.newValues = newOptions, newValues
	return nil
}
func SetOptions(ctx context.Context, store OptionsStore, shopID, productID string, in Definition) error {
	newOptions, newValues := in.newOptions, in.newValues
	_, catalogLockProductIdentityErr := store.LockProductIdentity(ctx, LockProductIdentityInput{ShopID: shopID, ProductID: productID})

	if e := catalogLockProductIdentityErr; e != nil {
		return e
	}
	var existing, assigned int
	catalogReadOptionCountsRow, catalogReadOptionCountsErr := store.ReadOptionCounts(ctx, ReadOptionCountsInput{ShopID: shopID, ProductID: productID})
	if catalogReadOptionCountsErr == nil {
		existing = int(catalogReadOptionCountsRow.OptionCount)
		assigned = int(catalogReadOptionCountsRow.AssignmentCount)
	}
	if e := catalogReadOptionCountsErr; e != nil {
		return e
	}
	seen := map[string]bool{}
	for i := range in.Options {
		o := &in.Options[i]
		o.Label = strings.TrimSpace(o.Label)
		if len([]rune(o.Label)) < 1 || len([]rune(o.Label)) > 80 || len(o.Values) > 100 {
			return fault.InvalidOptions
		}
		if newOptions[o.ID] {
			if assigned > 0 {
				return fault.VariantStructureLocked
			}
			existing++
			if existing > 5 {
				return fault.ExistingOptionLimit
			}
			if e := store.CreateOption(ctx, CreateOptionInput{OptionID: o.ID, ShopID: shopID, ProductID: productID, Label: o.Label, Position: int32(existing - 1)}); e != nil {
				return e
			}
		} else {
			if seen[o.ID] {
				return fault.DuplicateOption
			}
			n, e := store.RenameOption(ctx, RenameOptionInput{Label: o.Label, ShopID: shopID, ProductID: productID, OptionID: o.ID})
			if e != nil {
				return e
			}
			if n != 1 {
				return fault.ForeignOption
			}
		}
		seen[o.ID] = true
		var valueCount int
		catalogCountOptionValuesRow, catalogCountOptionValuesErr := store.CountOptionValues(ctx, CountOptionValuesInput{ShopID: shopID, ProductID: productID, OptionID: o.ID})
		if catalogCountOptionValuesErr == nil {
			valueCount = int(catalogCountOptionValuesRow)
		}
		if e := catalogCountOptionValuesErr; e != nil {
			return e
		}
		seenValues := map[string]bool{}
		for j := range o.Values {
			v := &o.Values[j]
			v.Label = strings.TrimSpace(v.Label)
			if len([]rune(v.Label)) < 1 || len([]rune(v.Label)) > 80 {
				return fault.InvalidOptionValue
			}
			if newValues[v.ID] {
				valueCount++
				if valueCount > 100 {
					return fault.OptionValueLimitReached
				}
				if e := store.CreateOptionValue(ctx, CreateOptionValueInput{ValueID: v.ID, ShopID: shopID, ProductID: productID, OptionID: o.ID, Label: v.Label, Position: int32(valueCount - 1)}); e != nil {
					return e
				}
			} else {
				if seenValues[v.ID] {
					return fault.DuplicateOptionValue
				}
				n, e := store.RenameOptionValue(ctx, RenameOptionValueInput{Label: v.Label, ShopID: shopID, ProductID: productID, OptionID: o.ID, ValueID: v.ID})
				if e != nil {
					return e
				}
				if n != 1 {
					return fault.ForeignOptionValue
				}
			}
			seenValues[v.ID] = true
		}
	}
	if existing > 0 && len(in.Options) > 0 {
		if e := store.SetChoicesMode(ctx, SetChoicesModeInput{ShopID: shopID, ProductID: productID}); e != nil {
			return e
		}
		e := store.ArchiveDefaultVariant(ctx, ArchiveDefaultVariantInput{ShopID: shopID, ProductID: productID})
		if e != nil {
			return e
		}
		e = store.DraftWithoutVariants(ctx, DraftWithoutVariantsInput{ShopID: shopID, ProductID: productID})
		return e
	}
	return nil
}
