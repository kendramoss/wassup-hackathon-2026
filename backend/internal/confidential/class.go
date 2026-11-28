package confidential

// Class is the kind of confidential value a span or token stands for. The
// first eleven are the detection classes frozen in eval/privacy/protocol.json;
// the plant classes are private structured fields of a domain.Product.
type Class string

const (
	ClassPerson    Class = "person_name"
	ClassCompany   Class = "company_name"
	ClassEmail     Class = "email"
	ClassPhone     Class = "phone"
	ClassAddress   Class = "postal_address"
	ClassTaxID     Class = "tax_id"
	ClassBank      Class = "bank_account"
	ClassURL       Class = "url"
	ClassIP        Class = "ip_address"
	ClassMetadata  Class = "document_metadata"
	ClassOrderRef  Class = "order_reference"
	ClassPlantID   Class = "plant_id"
	ClassPlantName Class = "plant_name"
	ClassGroup     Class = "functional_group"
)

// tokenCode is the short upper-case prefix a class's tokens carry.
var tokenCode = map[Class]string{
	ClassPerson: "PERSON", ClassCompany: "COMPANY", ClassEmail: "EMAIL", ClassPhone: "PHONE",
	ClassAddress: "ADDRESS", ClassTaxID: "TAXID", ClassBank: "BANK", ClassURL: "URL",
	ClassIP: "IP", ClassMetadata: "META", ClassOrderRef: "ORDER", ClassPlantID: "PLANT",
	ClassPlantName: "SITE", ClassGroup: "GROUP",
}

// Classes lists every class in a stable order.
func Classes() []Class {
	return []Class{ClassPerson, ClassCompany, ClassEmail, ClassPhone, ClassAddress, ClassTaxID,
		ClassBank, ClassURL, ClassIP, ClassMetadata, ClassOrderRef, ClassPlantID, ClassPlantName, ClassGroup}
}
