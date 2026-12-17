
## Load Bats helpers; run each test in its own temporary directory
setup() {
    load 'test_helper/bats-support/load'
    load 'test_helper/bats-assert/load'
    load 'test_helper/bats-file/load'

    ## Binary under test (override with SYMLINK2FILE_BIN)
    BIN="${SYMLINK2FILE_BIN:-$BATS_TEST_DIRNAME/../symlink2file}"
    cd "$BATS_TEST_TMPDIR"
}

skip_if_root() {
    if [[ $(id -u) -eq 0 ]]; then
        skip "permission checks do not apply to root"
    fi
}

## No temporary files of symlink2file left anywhere below the given directory
assert_no_leftovers() {
    run find "$1" -name '.symlink2file-tmp-*'
    assert_output ""
}

@test "can run symlink2file" {
    "$BIN" -h
}

@test "symlinking workflow ok" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"

    ## Check if links are correctly created
    assert_symlink_to test_files/111.txt test_symlinks/111.txt
}


@test "broken links, keep" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"
    ln -s "$(pwd)/test_files/222.txt" "./test_symlinks/222.txt"

    ## MD5 of original file
    original_md5=$(md5sum ./test_files/111.txt | awk '{ print $1 }')

    ## Replace symlinks
    run "$BIN" --broken-symlinks keep ./test_symlinks
    assert_success

    ## Original and symlinked files are OK
    assert_exist ./test_files/111.txt
    assert_exist ./test_symlinks/111.txt

    ## Broken link kept
    assert_link_exists ./test_symlinks/222.txt
    assert_file_not_exists ./test_symlinks/222.txt

    ## Backup in place
    assert_link_exists ./test_symlinks/.symlink2file/111.txt

    ## No broken backup
    assert_link_not_exists ./test_symlinks/.symlink2file/222.txt

    ## MD5 of replaced symlink
    replaced_md5=$(md5sum ./test_symlinks/111.txt | awk '{ print $1 }')

    ## Validate MD5
    assert_equal $original_md5 $replaced_md5
}

@test "broken links, delete" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"
    ln -s "$(pwd)/test_files/222.txt" "./test_symlinks/222.txt"

    run "$BIN" --broken-symlinks delete ./test_symlinks
    assert_success

    ## Original and symlinked files are OK
    assert_exist ./test_files/111.txt
    assert_exist ./test_symlinks/111.txt

    ## Broken link removed
    assert_link_not_exists ./test_symlinks/222.txt
    assert_file_not_exists ./test_symlinks/222.txt

    ## Backups in place
    assert_link_exists ./test_symlinks/.symlink2file/111.txt
    assert_link_exists ./test_symlinks/.symlink2file/222.txt
}


@test "backup enabled" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"

    ## No backup dir prior the run, symlink present
    assert_dir_not_exists ./test_symlinks/.symlink2file/
    assert_link_exists ./test_symlinks/111.txt

    run "$BIN" ./test_symlinks
    assert_success

    ## Backup dir created, symlink inside
    assert_dir_exists ./test_symlinks/.symlink2file/
    assert_link_exists ./test_symlinks/.symlink2file/111.txt

    ## Link was replaced with original file
    assert_link_not_exists ./test_symlinks/111.txt
    assert_file_exists ./test_symlinks/111.txt
}


@test "backup disabled" {
    mkdir -p ./test_files ./test_symlinks/
    echo 111 > test_files/111.txt
    ln -s "$(pwd)/test_files/111.txt" "./test_symlinks/111.txt"

    ## No backup dir prior the run, symlink present
    assert_dir_not_exists ./test_symlinks/.symlink2file/
    assert_link_exists ./test_symlinks/111.txt

    run "$BIN" --no-backup ./test_symlinks
    assert_success

    ## Backup dir is missing
    assert_dir_not_exists ./test_symlinks/.symlink2file/

    ## Link was replaced with original file
    assert_link_not_exists ./test_symlinks/111.txt
    assert_file_exists ./test_symlinks/111.txt
}

@test "multiple files, md5" {
    mkdir -p ./test_files ./test_symlinks/

    ## Generate 10 random files of 100kB each
    for i in {1..10}; do
        dd if=/dev/urandom of="./test_files/file_${i}.txt" bs=100 count=1024 2>/dev/null
    done

    ## Create symlinks
    for file in $(pwd)/test_files/*; do
        ln -s "$file" ./test_symlinks/$(basename "$file")
    done

    ## Replace symlinks
    run "$BIN" ./test_symlinks
    assert_success

    ## Compare MD5 checksums of original files and replaced symlinks
    for file in ./test_files/*; do

        filename=$(basename "$file")

        ## Calculate MD5 checksums
        original_md5=$(md5sum "$file" | awk '{print $1}')
        replaced_md5=$(md5sum ./test_symlinks/"${filename}" | awk '{print $1}')

        ## Validate MD5s
        assert_equal $original_md5 $replaced_md5
    done
}

@test "chained symlinks resolve correctly" {
    mkdir -p ./test_files ./test_symlinks/

    # Create original file
    echo "test content for symlink2file" > test_files/original.txt

    # Create chain of symlinks
    ln -s "$(pwd)/test_files/original.txt" "./test_files/link1.txt"
    ln -s "$(pwd)/test_files/link1.txt" "./test_files/link2.txt"
    ln -s "$(pwd)/test_files/link2.txt" "./test_symlinks/final.txt"

    # Verify initial state
    assert_file_exists ./test_files/original.txt
    assert_symlink_to test_files/original.txt test_files/link1.txt
    assert_symlink_to test_files/link1.txt test_files/link2.txt
    assert_symlink_to test_files/link2.txt test_symlinks/final.txt

    # Replace symlink
    run "$BIN" ./test_symlinks
    assert_success

    # Verify the final symlink was replaced with a regular file
    assert_file_exists     ./test_symlinks/final.txt
    assert_link_not_exists ./test_symlinks/final.txt

    # Verify content matches
    original_md5=$(md5sum ./test_files/original.txt | awk '{ print $1 }')
    final_md5=$(md5sum ./test_symlinks/final.txt | awk '{ print $1 }')
    assert_equal $original_md5 $final_md5

    # Verify backup was created
    assert_link_exists ./test_symlinks/.symlink2file/final.txt
}

@test "directory symlinks are materialized and nested symlinks are replaced" {
    mkdir -p ./test_files/source_dir/subdir ./test_symlinks/

    echo "root file" > ./test_files/source_dir/root.txt
    echo "nested file" > ./test_files/source_dir/subdir/nested.txt
    echo "linked content" > ./test_files/shared.txt

    ln -s "$(pwd)/test_files/shared.txt" "./test_files/source_dir/linked.txt"
    ln -s "$(pwd)/test_files/source_dir" "./test_symlinks/dirlink"

    run "$BIN" ./test_symlinks
    assert_success

    assert_dir_exists ./test_symlinks/dirlink
    assert_link_not_exists ./test_symlinks/dirlink
    assert_link_exists ./test_symlinks/.symlink2file/dirlink

    assert_file_exists ./test_symlinks/dirlink/root.txt
    assert_file_exists ./test_symlinks/dirlink/subdir/nested.txt
    assert_file_exists ./test_symlinks/dirlink/linked.txt
    assert_link_not_exists ./test_symlinks/dirlink/linked.txt

    original_root_md5=$(md5sum ./test_files/source_dir/root.txt | awk '{ print $1 }')
    copied_root_md5=$(md5sum ./test_symlinks/dirlink/root.txt | awk '{ print $1 }')
    assert_equal $original_root_md5 $copied_root_md5

    original_nested_md5=$(md5sum ./test_files/source_dir/subdir/nested.txt | awk '{ print $1 }')
    copied_nested_md5=$(md5sum ./test_symlinks/dirlink/subdir/nested.txt | awk '{ print $1 }')
    assert_equal $original_nested_md5 $copied_nested_md5

    original_linked_md5=$(md5sum ./test_files/shared.txt | awk '{ print $1 }')
    copied_linked_md5=$(md5sum ./test_symlinks/dirlink/linked.txt | awk '{ print $1 }')
    assert_equal $original_linked_md5 $copied_linked_md5

    assert_dir_exists ./test_files/source_dir
    assert_link_exists ./test_files/source_dir/linked.txt

    ## No nested backups inside the copied directory
    assert_dir_not_exists ./test_symlinks/dirlink/.symlink2file
}

}
