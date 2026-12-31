package management

import (
	"errors"

	"inshopa.ir/engine/core/fault"
)

func Describe(err error) *Problem {
	var code fault.Code
	if !errors.As(err, &code) {
		return nil
	}
	switch code {
	case fault.BulkEditChanged:
		return &Problem{409, "BULK_EDIT_CHANGED", "errors.bulk_edit_changed"}
	case fault.CancellationApprovalFinal:
		return &Problem{409, "CANCELLATION_APPROVAL_FINAL", "errors.cancellation_approval_final"}
	case fault.CancellationPaymentInvalid:
		return &Problem{409, "CANCELLATION_PAYMENT_INVALID", "errors.cancellation_payment_invalid"}
	case fault.CancellationAlreadyWithdrawn:
		return &Problem{409, "REFUND_STATE_INVALID", "errors.cancellation_withdrawal_invalid"}
	case fault.CancellationWithdrawalInvalid:
		return &Problem{409, "CANCELLATION_WITHDRAWAL_INVALID", "errors.cancellation_withdrawal_invalid"}
	case fault.CartLimit:
		return &Problem{400, "CART_LIMIT", "errors.cart_limit"}
	case fault.Conflict:
		return &Problem{409, "CONFLICT", "errors.conflict"}
	case fault.DestinationUnsupported:
		return &Problem{422, "DESTINATION_UNSUPPORTED", "errors.destination_unsupported"}
	case fault.EditSnapshotRequired:
		return &Problem{422, "EDIT_SNAPSHOT_REQUIRED", "errors.edit_snapshot_required"}
	case fault.EmptyCart:
		return &Problem{409, "EMPTY_CART", "errors.empty_cart"}
	case fault.ReservationExpired:
		return &Problem{409, "FRESH_CHECKOUT_REQUIRED", "errors.fresh_checkout_required.expired"}
	case fault.FreshOrderRequired:
		return &Problem{409, "FRESH_CHECKOUT_REQUIRED", "errors.fresh_checkout_required.fresh_order_required"}
	case fault.FulfillmentChanged:
		return &Problem{409, "FULFILLMENT_CHANGED", "errors.fulfillment_changed"}
	case fault.FulfillmentNotAllowed:
		return &Problem{409, "FULFILLMENT_NOT_ALLOWED", "errors.fulfillment_not_allowed"}
	case fault.CheckoutKeyConflict:
		return &Problem{409, "IDEMPOTENCY_CONFLICT", "errors.idempotency_conflict.checkout_conflict"}
	case fault.RequestKeyConflict:
		return &Problem{409, "IDEMPOTENCY_CONFLICT", "errors.idempotency_conflict.request_conflict"}
	case fault.InvalidBulkEdit:
		return &Problem{422, "INVALID_BULK_EDIT", "errors.invalid_bulk_edit"}
	case fault.ForeignCombinationValue:
		return &Problem{422, "INVALID_COMBINATION", "errors.invalid_combination.foreign_value"}
	case fault.SelectionRequired:
		return &Problem{422, "INVALID_COMBINATION", "errors.invalid_combination.selection_required"}
	case fault.InvalidDestination:
		return &Problem{400, "INVALID_DESTINATION", "errors.invalid_destination"}
	case fault.InvalidFulfillment:
		return &Problem{400, "INVALID_FULFILLMENT", "errors.invalid_fulfillment"}
	case fault.DuplicateOption:
		return &Problem{422, "INVALID_OPTIONS", "errors.invalid_options.duplicate_option"}
	case fault.DuplicateOptionValue:
		return &Problem{422, "INVALID_OPTIONS", "errors.invalid_options.duplicate_value"}
	case fault.ForeignOption:
		return &Problem{422, "INVALID_OPTIONS", "errors.invalid_options.foreign_option"}
	case fault.ForeignOptionValue:
		return &Problem{422, "INVALID_OPTIONS", "errors.invalid_options.foreign_value"}
	case fault.InvalidOptions:
		return &Problem{422, "INVALID_OPTIONS", "errors.invalid_options.invalid"}
	case fault.InvalidOptionValue:
		return &Problem{422, "INVALID_OPTIONS", "errors.invalid_options.invalid_value"}
	case fault.InvalidPrice:
		return &Problem{409, "INVALID_PRICE", "errors.invalid_price"}
	case fault.InvalidProduct:
		return &Problem{422, "INVALID_PRODUCT", "errors.invalid_product"}
	case fault.InvalidQuantity:
		return &Problem{400, "INVALID_QUANTITY", "errors.invalid_quantity"}
	case fault.InvalidVariant:
		return &Problem{422, "INVALID_VARIANT", "errors.invalid_variant.invalid"}
	case fault.InvalidVariantTerms:
		return &Problem{422, "INVALID_VARIANT", "errors.invalid_variant.price_stock_status_invalid"}
	case fault.InvalidVariantSKU:
		return &Problem{422, "INVALID_VARIANT", "errors.invalid_variant.sku_invalid"}
	case fault.NoActiveVariant:
		return &Problem{409, "NO_ACTIVE_VARIANT", "errors.no_active_variant"}
	case fault.RefundOrderNotFound:
		return &Problem{404, "NOT_FOUND", "errors.not_found.order"}
	case fault.RefundRequestNotFound:
		return &Problem{404, "NOT_FOUND", "errors.not_found.request"}
	case fault.ExistingOptionLimit:
		return &Problem{409, "OPTION_LIMIT_REACHED", "errors.option_limit_reached.limit"}
	case fault.ProductOptionLimit:
		return &Problem{422, "OPTION_LIMIT_REACHED", "errors.option_limit_reached.product_limit"}
	case fault.OptionValueLimitReached:
		return &Problem{409, "OPTION_VALUE_LIMIT_REACHED", "errors.option_value_limit_reached"}
	case fault.OrderAlreadyShipped:
		return &Problem{409, "ORDER_ALREADY_SHIPPED", "errors.order_already_shipped"}
	case fault.OrderNotFound:
		return &Problem{404, "ORDER_NOT_FOUND", "errors.order_not_found"}
	case fault.OrderRefunded:
		return &Problem{409, "ORDER_REFUNDED", "errors.order_refunded"}
	case fault.PaymentBeingChecked:
		return &Problem{409, "PAYMENT_BEING_CHECKED", "errors.payment_being_checked"}
	case fault.PaymentInvalid:
		return &Problem{400, "PAYMENT_INVALID", "errors.payment_invalid"}
	case fault.PhoneVerificationRequired:
		return &Problem{403, "PHONE_VERIFICATION_REQUIRED", "errors.phone_verification_required.verify"}
	case fault.ProductChanged:
		return &Problem{409, "PRODUCT_CHANGED", "errors.product_changed"}
	case fault.ProductLimitReached:
		return &Problem{409, "PRODUCT_LIMIT_REACHED", "errors.product_limit_reached"}
	case fault.ProductNotFound:
		return &Problem{404, "PRODUCT_NOT_FOUND", "errors.product_not_found"}
	case fault.ProductSnapshotRequired:
		return &Problem{422, "PRODUCT_SNAPSHOT_REQUIRED", "errors.product_snapshot_required"}
	case fault.QuoteNotFound:
		return &Problem{404, "QUOTE_NOT_FOUND", "errors.quote_not_found"}
	case fault.InvalidRefundAction:
		return &Problem{400, "REFUND_ACTION_INVALID", "errors.refund_action_invalid.invalid"}
	case fault.SeparateReturnRequired:
		return &Problem{400, "REFUND_ACTION_INVALID", "errors.refund_action_invalid.separate_return_required"}
	case fault.RefundAlreadyOpen:
		return &Problem{409, "REFUND_ALREADY_OPEN", "errors.refund_already_open"}
	case fault.InvalidApprovedAmount:
		return &Problem{409, "REFUND_AMOUNT_EXCEEDED", "errors.refund_amount_exceeded.approved_invalid"}
	case fault.RequestExceedsBalance:
		return &Problem{409, "REFUND_AMOUNT_EXCEEDED", "errors.refund_amount_exceeded.requested_exceeds_balance"}
	case fault.ReturnExceedsApproval:
		return &Problem{409, "REFUND_AMOUNT_EXCEEDED", "errors.refund_amount_exceeded.return_exceeds_approved"}
	case fault.RefundExceedsPayment:
		return &Problem{409, "REFUND_AMOUNT_EXCEEDED", "errors.refund_amount_exceeded.total_exceeds_payment"}
	case fault.RefundApprovalRequired:
		return &Problem{409, "REFUND_APPROVAL_REQUIRED", "errors.refund_approval_required"}
	case fault.RefundInputInvalid:
		return &Problem{400, "REFUND_INPUT_INVALID", "errors.refund_input_invalid"}
	case fault.RefundKindInvalid:
		return &Problem{400, "REFUND_KIND_INVALID", "errors.refund_kind_invalid"}
	case fault.RefundOutcomeRequired:
		return &Problem{400, "REFUND_OUTCOME_REQUIRED", "errors.refund_outcome_required"}
	case fault.ConflictingRefundEvidence:
		return &Problem{409, "REFUND_REFERENCE_CONFLICT", "errors.refund_reference_conflict.contradictory_evidence"}
	case fault.DuplicateRefundReference:
		return &Problem{409, "REFUND_REFERENCE_CONFLICT", "errors.refund_reference_conflict.duplicate_reference"}
	case fault.RefundRequired:
		return &Problem{409, "REFUND_REQUIRED", "errors.refund_required"}
	case fault.RefundApprovalForbidden:
		return &Problem{409, "REFUND_STATE_INVALID", "errors.refund_state_invalid.cannot_approve"}
	case fault.RefundAlreadyReturned:
		return &Problem{409, "REFUND_STATE_INVALID", "errors.refund_state_invalid.cannot_reject_after_return"}
	case fault.RestockCapacityExceeded:
		return &Problem{409, "RESTOCK_CAPACITY_EXCEEDED", "errors.restock_capacity_exceeded"}
	case fault.RestockExceeded:
		return &Problem{409, "RESTOCK_EXCEEDED", "errors.restock_exceeded"}
	case fault.InvalidRestockItems:
		return &Problem{400, "RESTOCK_INVALID", "errors.restock_invalid.positive_unique_items_required"}
	case fault.TooManyRestockItems:
		return &Problem{400, "RESTOCK_INVALID", "errors.restock_invalid.too_many_items"}
	case fault.RestockItemInvalid:
		return &Problem{400, "RESTOCK_ITEM_INVALID", "errors.restock_item_invalid"}
	case fault.RestockExceedsConsumed:
		return &Problem{409, "RESTOCK_NOT_CONSUMED", "errors.restock_not_consumed.exceeds_consumed"}
	case fault.NoSoldStock:
		return &Problem{409, "RESTOCK_NOT_CONSUMED", "errors.restock_not_consumed.no_sold_stock"}
	case fault.SellerResponseRequired:
		return &Problem{400, "SELLER_RESPONSE_REQUIRED", "errors.seller_response_required"}
	case fault.ShipmentOnHold:
		return &Problem{409, "SHIPMENT_ON_HOLD", "errors.shipment_on_hold"}
	case fault.GatewayNotReady:
		return &Problem{409, "GATEWAY_NOT_READY", "errors.gateway_not_ready"}
	case fault.ShippingNotReady:
		return &Problem{409, "SHIPPING_NOT_READY", "errors.shipping_not_ready"}
	case fault.SimpleConversionValuesRequired:
		return &Problem{422, "INVALID_VARIANT", "errors.simple_conversion_values_required"}
	case fault.StockOverflow:
		return &Problem{422, "STOCK_OVERFLOW", "errors.stock_overflow"}
	case fault.StockUnavailable:
		return &Problem{409, "STOCK_UNAVAILABLE", "errors.stock_unavailable"}
	case fault.VariantChanged:
		return &Problem{409, "VARIANT_CHANGED", "errors.variant_changed"}
	case fault.VariantCombinationExists:
		return &Problem{409, "VARIANT_COMBINATION_EXISTS", "errors.variant_combination_exists"}
	case fault.VariantLimitReached:
		return &Problem{409, "VARIANT_LIMIT_REACHED", "errors.variant_limit_reached"}
	case fault.VariantModeMismatch:
		return &Problem{409, "VARIANT_MODE_MISMATCH", "errors.variant_mode_mismatch"}
	case fault.VariantNotFound:
		return &Problem{404, "VARIANT_NOT_FOUND", "errors.variant_not_found.not_found"}
	case fault.ProductVariantNotFound:
		return &Problem{404, "VARIANT_NOT_FOUND", "errors.variant_not_found.product_variant_not_found"}
	case fault.VariantSnapshotRequired:
		return &Problem{422, "VARIANT_SNAPSHOT_REQUIRED", "errors.variant_snapshot_required"}
	case fault.VariantStructureLocked:
		return &Problem{409, "VARIANT_STRUCTURE_LOCKED", "errors.variant_structure_locked"}
	case fault.VerifiedChargeMissing:
		return &Problem{409, "VERIFIED_CHARGE_REQUIRED", "errors.verified_charge_required.charge_not_found"}
	case fault.PaymentUnresolved:
		return &Problem{409, "VERIFIED_CHARGE_REQUIRED", "errors.verified_charge_required.payment_unresolved"}
	}
	return nil
}

type Problem struct {
	Status    int
	Code, Key string
}

func (p *Problem) Error() string { return p.Code }
