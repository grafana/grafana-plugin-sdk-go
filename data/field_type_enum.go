package data

// EnumItemIndex is the value of an enum field (FieldTypeEnum and FieldTypeNullableEnum). It is
// backed by a uint16 and indexes the enum's text values in the field's config
// (FieldConfig.TypeConfig.Enum).
type EnumItemIndex uint16
