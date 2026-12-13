# The bucket, key, region and allowed account are given by infra/tf.sh.
terraform {
  backend "s3" {}
}
